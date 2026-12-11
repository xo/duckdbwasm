package duckdbwasm

import (
	"context"
	"database/sql/driver"
	"fmt"
	"io"
	"sync"
)

// Connector opens connections. It owns one instance of DuckDB and one
// database in memory in it, which it makes at the first connection and which
// every connection it opens shares. Close it after every connection is
// closed, and database/sql does that when the DB is closed (D4).
type Connector struct {
	cfg Config

	mu  sync.Mutex
	mod *module
	db  uint32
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
// configuration.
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
		db, err := openDB(ctx, mod, c.cfg.Settings)
		if err != nil {
			_ = mod.close(ctx)
			return nil, err
		}
		c.mod, c.db = mod, db
	}
	return connect(ctx, c.mod, c.db)
}

// openDB opens the database in memory.
func openDB(ctx context.Context, mod *module, settings map[string]string) (uint32, error) {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	b := encodeSettings(settings)
	ptr, err := mod.alloc(ctx, b, false)
	if err != nil {
		return 0, err
	}
	defer mod.free(ctx, ptr)
	if err := mod.run(ctx, fnOpen, ptr, uint32(len(b)), mod.scratch); err != nil {
		return 0, fmt.Errorf("opening the database: %w", err)
	}
	return mod.out(0), nil
}

// Close frees the instance of DuckDB and the database in it. A connection
// that is still open fails from then on.
func (c *Connector) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mod == nil {
		return nil
	}
	// database/sql gives Close no context, and freeing the module does not
	// wait on anything a context can cancel. The memory of the module holds
	// the database, so freeing the module frees it too.
	err := c.mod.close(context.Background())
	c.mod, c.db = nil, 0
	return err
}
