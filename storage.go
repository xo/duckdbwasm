package duckdbwasm

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
)

// Loader returns the content of the database file name. name is the name of
// the data source name with a slash in front. To start an empty database,
// return nil data, or an error that matches fs.ErrNotExist. Any other error
// fails the open.
type Loader func(ctx context.Context, name string) ([]byte, error)

// Saver writes data, the content of a database that a Loader loaded, to the
// file name. The connector calls it when it closes, which database/sql does
// when the DB closes, and only when the content changed.
type Saver func(ctx context.Context, name string, data []byte) error

// storage holds the Loader and the Saver. It is the one state in the package
// that a caller sets, and only the program that starts a client sets it
// (D12).
var storage struct {
	mu   sync.Mutex
	load Loader
	save Saver
}

// SetLoader makes load the source of each database that has a name. The
// first connection of each connector calls it once and opens what it returns
// as a DuckDB database file, which every connection of that connector then
// shares. A database with no name stays in memory and empty. SetLoader(nil)
// removes the loader, and every database is in memory again.
//
// Call it from the program that starts the client, before the client opens
// a database, and never from init. A loader is one for the whole process, so
// the client passes an absolute name, such as /home/user/sales.duckdb. A
// relative name is not resolved against a directory, and gets a slash in
// front.
func SetLoader(load Loader) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	storage.load = load
}

// SetSaver makes save the place where a database that the loader loaded is
// written when its connector closes, if its content changed. SetSaver(nil)
// removes the saver. Call it as SetLoader is called.
func SetSaver(save Saver) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	storage.save = save
}

// loader returns the Loader, or nil.
func loader() Loader {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	return storage.load
}

// saver returns the Saver, or nil.
func saver() Saver {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	return storage.save
}

// fileName returns the name of the file of a database, with one slash in
// front, or "" for a database in memory.
func fileName(name string) string {
	if name == "" || name == ":memory:" {
		return ""
	}
	return "/" + strings.TrimLeft(name, "/")
}

// loadFile calls load for name and returns the content, or nil for an empty
// database.
func loadFile(ctx context.Context, load Loader, name string) ([]byte, error) {
	data, err := load(ctx, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("loading %s: %w", name, err)
	}
	return data, nil
}

// putFile makes the file name in the file system of the module hold data.
func putFile(ctx context.Context, mod *module, name string, data []byte) error {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	p, err := mod.alloc(ctx, []byte(name), false)
	if err != nil {
		return err
	}
	defer mod.free(ctx, p)
	d, err := mod.alloc(ctx, data, false)
	if err != nil {
		return err
	}
	defer mod.free(ctx, d)
	return mod.run(ctx, fnPutFile, p, uint32(len(name)), d, uint32(len(data)))
}

// getFile returns the content of the file name in the file system of the
// module and its SHA-256.
func getFile(ctx context.Context, mod *module, name string) ([]byte, [sha256.Size]byte, error) {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	p, err := mod.alloc(ctx, []byte(name), false)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	defer mod.free(ctx, p)
	if err := mod.run(ctx, fnGetFile, p, uint32(len(name)), mod.scratch); err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	data := mod.outBytes(0)
	return data, sha256.Sum256(data), nil
}
