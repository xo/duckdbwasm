package duckdbwasm

import (
	"context"
	"database/sql/driver"
	"io"
	"reflect"
)

// Rows is the result of a query. The whole result is in the module. Next
// makes one call into the module for each chunk of up to 2048 rows, and
// decodes the rows of the chunk one at a time (D11).
type Rows struct {
	s    *Stmt
	own  bool
	res  uint32
	cols []column
	// buf holds the rows of the chunk that Next has not read yet, and n
	// is their count.
	buf  []byte
	n    int
	done bool
}

var (
	_ driver.Rows                           = (*Rows)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*Rows)(nil)
	_ driver.RowsColumnTypeScanType         = (*Rows)(nil)
	_ driver.RowsColumnTypeNullable         = (*Rows)(nil)
)

// Columns returns the names of the columns.
func (r *Rows) Columns() []string {
	out := make([]string, len(r.cols))
	for i, c := range r.cols {
		out[i] = c.name
	}
	return out
}

// ColumnTypeDatabaseTypeName returns the type of the column as DuckDB names
// it, such as INTEGER, VARCHAR or DECIMAL(18,3).
func (r *Rows) ColumnTypeDatabaseTypeName(i int) string {
	return r.cols[i].typ
}

// ColumnTypeScanType returns the Go type of a value of the column that is
// not NULL.
func (r *Rows) ColumnTypeScanType(i int) reflect.Type {
	return r.cols[i].scanType()
}

// ColumnTypeNullable reports that the driver does not know whether a column
// of a result can be NULL.
func (*Rows) ColumnTypeNullable(int) (bool, bool) {
	return false, false
}

// Next reads the next row into dest.
func (r *Rows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	if r.n == 0 {
		if err := r.fetch(); err != nil {
			r.done = true
			return err
		}
		if r.n == 0 {
			r.done = true
			return io.EOF
		}
	}
	rest, err := decodeRow(r.buf, r.cols, dest)
	if err != nil {
		r.done = true
		return err
	}
	r.buf = rest
	r.n--
	return nil
}

// fetch reads the next chunk of the result.
func (r *Rows) fetch() error {
	mod := r.s.c.mod
	mod.mu.Lock()
	defer mod.mu.Unlock()
	if r.res == 0 || mod.m == nil {
		return ErrClosed
	}
	// Reading a chunk of a result that is already in memory waits on
	// nothing, and Next gives no context.
	ctx := context.Background()
	if err := mod.run(ctx, fnFetch, r.res, mod.scratch); err != nil {
		return err
	}
	r.n = int(mod.out(2))
	r.buf = mod.outBytes(0)
	return nil
}

// Close frees the result, and the statement too if the rows own it.
func (r *Rows) Close() error {
	mod := r.s.c.mod
	mod.mu.Lock()
	defer mod.mu.Unlock()
	r.done, r.buf, r.n = true, nil, 0
	if r.res != 0 && mod.m != nil {
		_, _ = mod.call(context.Background(), fnFreeResult, r.res)
	}
	r.res = 0
	if r.own {
		return r.s.finalize()
	}
	return nil
}
