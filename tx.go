package duckdbwasm

import (
	"context"
	"database/sql"
	"database/sql/driver"
)

// tx is a transaction.
type tx struct {
	c *Conn
}

// Begin starts a transaction.
func (c *Conn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

// BeginTx starts a transaction. DuckDB has one isolation level, which is
// snapshot isolation, so any other level is an error.
func (c *Conn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	switch sql.IsolationLevel(opts.Isolation) {
	case sql.LevelDefault, sql.LevelSnapshot:
	default:
		return nil, ErrIsolation
	}
	stmt := "BEGIN TRANSACTION"
	if opts.ReadOnly {
		stmt += " READ ONLY"
	}
	if _, err := c.ExecContext(ctx, stmt, nil); err != nil {
		return nil, err
	}
	return &tx{c: c}, nil
}

// Commit commits the transaction.
func (t *tx) Commit() error {
	// database/sql gives Commit and Rollback no context.
	_, err := t.c.ExecContext(context.Background(), "COMMIT", nil)
	return err
}

// Rollback rolls the transaction back.
func (t *tx) Rollback() error {
	_, err := t.c.ExecContext(context.Background(), "ROLLBACK", nil)
	return err
}
