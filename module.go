package duckdbwasm

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

// moduleSHA256 is the SHA-256 of wasm/duckdb.wasm, which wasm/build.sh
// builds with zig. Change it each time the module is built again. The wazero
// build embeds the module and checks it at the first open, so every test
// fails when the two do not match. A browser build checks the module that it
// fetches (D13).
const moduleSHA256 = "1e2ed81ccdaae4793b4119acbd50ee4961d65fdda3c4b1ef3ac98485c9f98e10"

// moduleURL is the URL that a browser build fetches the module from.
var moduleURL struct {
	mu  sync.Mutex
	url string
}

// SetModuleURL sets the URL that a program built for a browser fetches the
// module of DuckDB from, at the first open. The default is "duckdb.wasm",
// which the browser resolves against the URL of the page. Copy
// wasm/duckdb.wasm of this module to that URL. The module is checked against
// its SHA-256 before it runs, so a different file fails the open (D13).
//
// Call it from the program that starts the client, before the first open,
// and never from init. A build that is not for a browser embeds the module
// and does not use the URL.
func SetModuleURL(url string) {
	moduleURL.mu.Lock()
	defer moduleURL.mu.Unlock()
	moduleURL.url = url
}

// checkModule returns ErrChecksum if b is not the module that this release
// of the package was built with.
func checkModule(b []byte) error {
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != moduleSHA256 {
		return fmt.Errorf("checking %d bytes with the SHA-256 %s: %w", len(b), got, ErrChecksum)
	}
	return nil
}

// fn names an export of the module. The order matches fnNames.
type fn int

// The exports that the Go side calls. wasm/build.sh exports malloc and free,
// and xo.cpp exports the ones that start with xo_.
const (
	fnMalloc fn = iota
	fnFree
	fnErrmsg
	fnVersion
	fnOpen
	fnClose
	fnConnect
	fnDisconnect
	fnAutocommit
	fnPrepare
	fnFinalize
	fnBind
	fnExecute
	fnColumns
	fnFetch
	fnFreeResult
	fnPutFile
	fnGetFile
	fnCount
)

// fnNames are the names of the exports, in the order of fn.
var fnNames = [fnCount]string{
	"malloc",
	"free",
	"xo_errmsg",
	"xo_version",
	"xo_open",
	"xo_close",
	"xo_connect",
	"xo_disconnect",
	"xo_autocommit",
	"xo_prepare",
	"xo_finalize",
	"xo_bind",
	"xo_execute",
	"xo_columns",
	"xo_fetch",
	"xo_free_result",
	"xo_put_file",
	"xo_get_file",
}

// The results of an export of xo.cpp.
const (
	xoOK          = 0
	xoError       = 1
	xoInterrupted = 2
)

// scratchSize is the size of the scratch area of a module, which holds the
// array out that an export of xo.cpp writes.
const scratchSize = 32

// module is one instance of DuckDB and the lock that serializes every call
// into it. One connector owns one module, and every connection of that
// connector shares it (D4).
type module struct {
	mu      sync.Mutex
	m       *machine
	scratch uint32

	nextID int32
	flags  sync.Map // int32 to *atomic.Bool
}

// newModule instantiates DuckDB.
func newModule(ctx context.Context) (*module, error) {
	mod := new(module)
	m, err := newMachine(ctx, mod.interrupted)
	if err != nil {
		return nil, err
	}
	mod.m = m
	if mod.scratch, err = m.call(ctx, fnMalloc, scratchSize); err != nil {
		_ = m.close(ctx)
		return nil, err
	}
	if mod.scratch == 0 {
		_ = m.close(ctx)
		return nil, fmt.Errorf("allocating the scratch area: %w", ErrModule)
	}
	return mod, nil
}

// interrupted reports whether the connection id is canceled. The module calls
// it while a statement runs, on the goroutine that holds the lock.
func (mod *module) interrupted(id int32) bool {
	v, _ := mod.flags.Load(id)
	f, ok := v.(*atomic.Bool)
	return ok && f.Load()
}

// flag returns a new connection id.
func (mod *module) flag() int32 {
	id := atomic.AddInt32(&mod.nextID, 1)
	mod.flags.Store(id, new(atomic.Bool))
	return id
}

// close frees the module and every database in it.
func (mod *module) close(ctx context.Context) error {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	if mod.m == nil {
		return nil
	}
	err := mod.m.close(ctx)
	mod.m = nil
	return err
}

// The helpers below need mod.mu held.

// call calls an export.
func (mod *module) call(ctx context.Context, f fn, args ...uint32) (uint32, error) {
	if mod.m == nil {
		return 0, ErrClosed
	}
	return mod.m.call(ctx, f, args...)
}

// run calls an export of xo.cpp, which returns xoOK, xoError or
// xoInterrupted, and returns the error that the result stands for.
func (mod *module) run(ctx context.Context, f fn, args ...uint32) error {
	rc, err := mod.call(ctx, f, args...)
	if err != nil {
		return err
	}
	switch rc {
	case xoOK:
		return nil
	case xoInterrupted:
		if err := stopped(ctx); err != nil {
			return err
		}
	}
	err = mod.lastError(ctx)
	// A download stops at the deadline of the statement (D15).
	if errors.Is(err, ErrHTTP) {
		if ctxErr := stopped(ctx); ctxErr != nil {
			return ctxErr
		}
	}
	return err
}

// alloc copies b into memory that the caller frees with free. A string gets
// a NUL after it.
func (mod *module) alloc(ctx context.Context, b []byte, nul bool) (uint32, error) {
	n := uint32(len(b))
	if nul {
		n++
	}
	ptr, err := mod.call(ctx, fnMalloc, max(n, 1))
	if err != nil {
		return 0, err
	}
	if ptr == 0 {
		return 0, fmt.Errorf("allocating %d bytes: %w", n, ErrModule)
	}
	if nul {
		b = append(slices.Clip(b), 0)
	}
	mod.m.write(ptr, b)
	return ptr, nil
}

// free frees memory from alloc.
func (mod *module) free(ctx context.Context, ptr uint32) {
	if ptr != 0 && mod.m != nil {
		_, _ = mod.m.call(ctx, fnFree, ptr)
	}
}

// cstring reads a string that ends in a NUL. It reads in pieces, because the
// length is not known.
func (mod *module) cstring(ptr uint32) string {
	if ptr == 0 {
		return ""
	}
	var b []byte
	for {
		chunk := mod.m.read(ptr+uint32(len(b)), 256)
		if i := slices.Index(chunk, 0); i >= 0 {
			return string(append(b, chunk[:i]...))
		}
		b = append(b, chunk...)
	}
}

// out returns the i-th integer of the array out in the scratch area.
func (mod *module) out(i uint32) uint32 {
	return binary.LittleEndian.Uint32(mod.m.read(mod.scratch+4*i, 4))
}

// outBytes returns a copy of the buffer whose address and length are the
// integers i and i+1 of the array out.
func (mod *module) outBytes(i uint32) []byte {
	b := mod.m.read(mod.scratch+4*i, 8)
	ptr, n := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])
	if n == 0 {
		return nil
	}
	return mod.m.read(ptr, n)
}

// version returns the release of DuckDB in the module, such as v2.0.1.
func (mod *module) version(ctx context.Context) (string, error) {
	ptr, err := mod.call(ctx, fnVersion)
	if err != nil {
		return "", err
	}
	return mod.cstring(ptr), nil
}
