package duckdbwasm

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Connector opens connections. It owns one instance of DuckDB and one
// database in it, which it makes at the first connection and which every
// connection it opens shares. Close it after every connection is closed, and
// database/sql does that when the DB is closed (D4). The database is in
// memory, or is a file that the Loader gave (D12).
type Connector struct {
	cfg Config

	mu  sync.Mutex
	mod *module
	db  uint32
	// file is the name of the file that the Loader gave, or "", and sum is
	// the SHA-256 of its content after the open. Close saves the file when
	// the content changed.
	file string
	sum  [sha256.Size]byte
}

var (
	_ driver.Connector = (*Connector)(nil)
	_ io.Closer        = (*Connector)(nil)
)

// NewConnector returns a connector for cfg. It does not instantiate DuckDB
// until the first connection.
func NewConnector(cfg Config) *Connector {
	return &Connector{cfg: cfg}
}

// Driver returns the driver.
func (*Connector) Driver() driver.Driver { return &Driver{} }

// Connect opens a connection to the database of the connector. The first
// call instantiates DuckDB and opens the database with the settings of the
// configuration. When a Loader is set and the database has a name, the first
// call opens what the Loader gives (D12).
func (c *Connector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mod == nil {
		mod, err := newModule(ctx)
		if err != nil {
			return nil, err
		}
		if err := c.open(ctx, mod); err != nil {
			_ = mod.close(ctx)
			c.file = ""
			return nil, err
		}
		c.mod = mod
	}
	return connect(ctx, c.mod, c.db)
}

// open opens the database of the connector in mod: the file that the Loader
// gives, or else a database in memory. c.mu must be held.
func (c *Connector) open(ctx context.Context, mod *module) error {
	name, load := fileName(c.cfg.Name), loader()
	if name == "" || load == nil {
		db, err := openDB(ctx, mod, c.cfg.Settings, "")
		c.db = db
		return err
	}
	data, err := loadFile(ctx, load, name)
	if err != nil {
		return err
	}
	if data != nil {
		if err := putFile(ctx, mod, name, data); err != nil {
			return fmt.Errorf("loading %s: %w", name, err)
		}
	}
	if c.db, err = openDB(ctx, mod, c.cfg.Settings, name); err != nil {
		return fmt.Errorf("opening %s: %w", name, err)
	}
	if _, c.sum, err = getFile(ctx, mod, name); err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}
	c.file = name
	return nil
}

// openDB opens a database. An empty name opens one in memory, and any other
// name opens that file in the file system of the module.
func openDB(ctx context.Context, mod *module, settings map[string]string, name string) (uint32, error) {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	b := encodeSettings(settings)
	ptr, err := mod.alloc(ctx, b, false)
	if err != nil {
		return 0, err
	}
	defer mod.free(ctx, ptr)
	var path uint32
	if name != "" {
		if path, err = mod.alloc(ctx, []byte(name), false); err != nil {
			return 0, err
		}
		defer mod.free(ctx, path)
	}
	if err := mod.run(ctx, fnOpen, ptr, uint32(len(b)), path, uint32(len(name)), mod.scratch); err != nil {
		return 0, fmt.Errorf("opening the database: %w", err)
	}
	return mod.out(0), nil
}

// Close saves a database that the Loader gave, if its content changed and a
// Saver is set. Then it frees the instance of DuckDB and the database in it.
// A connection that is still open fails from then on.
func (c *Connector) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mod == nil {
		return nil
	}
	// database/sql gives Close no context. Freeing the module waits on
	// nothing that a context can cancel, and the Saver gets no deadline. The
	// memory of the module holds the database, so freeing the module frees
	// it too.
	ctx := context.Background()
	errs := []error{c.save(ctx)}
	errs = append(errs, c.mod.close(ctx))
	c.mod, c.db, c.file = nil, 0, ""
	return errors.Join(errs...)
}

// save closes the database that the Loader gave, so that DuckDB writes all
// of it to its file, and calls the Saver with the file if its content
// changed. c.mu must be held.
func (c *Connector) save(ctx context.Context) error {
	save := saver()
	if c.file == "" || save == nil {
		return nil
	}
	if err := closeDB(ctx, c.mod, c.db); err != nil {
		return fmt.Errorf("closing %s: %w", c.file, err)
	}
	data, sum, err := getFile(ctx, c.mod, c.file)
	if err != nil {
		return fmt.Errorf("reading %s: %w", c.file, err)
	}
	if sum == c.sum {
		return nil
	}
	if err := save(ctx, c.file, data); err != nil {
		return fmt.Errorf("saving %s: %w", c.file, err)
	}
	return nil
}

// closeDB closes a database, which writes a database file in full.
func closeDB(ctx context.Context, mod *module, db uint32) error {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	return mod.run(ctx, fnClose, db)
}
