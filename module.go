package duckdbwasm

import (
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

// wasmModule is DuckDB and wasm/xo.cpp, built by wasm/build.sh with zig. See
// docs/WASM.md.
//
//go:embed wasm/duckdb.wasm
var wasmModule []byte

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
	return mod.lastError(ctx)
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
