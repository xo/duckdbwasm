// Package duckdbwasm is a database/sql driver for DuckDB that needs no cgo.
//
// DuckDB is built for WebAssembly with zig and embedded in the package. In a
// Go program built for a browser, with GOOS=js GOARCH=wasm, the WebAssembly
// engine of the browser runs that module next to the Go program. On every
// other target, wazero runs it inside the Go program, with its interpreter.
// That build exists so that go test ./... runs anywhere, and it is slow and
// not meant for production (D1, D2, D9).
//
// Import it for its side effect and open a database:
//
//	import _ "github.com/xo/duckdbwasm"
//
//	db, err := sql.Open("duckdbwasm", "")
//
// Every database is in memory, and every connection of one sql.DB uses the
// same database (D4). [ParseDSN] describes the data source name.
package duckdbwasm

import (
	"context"
	"database/sql"
	"database/sql/driver"
)

// Name is the name the driver registers under.
const Name = "duckdbwasm"

func init() {
	sql.Register(Name, &Driver{})
}

// Driver is the database/sql driver.
type Driver struct{}

var (
	_ driver.Driver        = (*Driver)(nil)
	_ driver.DriverContext = (*Driver)(nil)
)

// Open opens a connection with a connector of its own. database/sql calls
// [Driver.OpenConnector] instead, so that the connections of one sql.DB share
// one database.
func (d *Driver) Open(dsn string) (driver.Conn, error) {
	c, err := d.OpenConnector(dsn)
	if err != nil {
		return nil, err
	}
	return c.Connect(context.Background())
}

// OpenConnector parses the data source name and returns a connector.
func (*Driver) OpenConnector(dsn string) (driver.Connector, error) {
	cfg, err := ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	return NewConnector(cfg), nil
}
