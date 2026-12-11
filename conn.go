package duckdbwasm

import (
	"context"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"sync/atomic"
)

// Conn is a connection to the database of its connector. A caller reaches the
// methods that are not part of database/sql through sql.Conn.Raw:
//
//	err := c.Raw(func(dc any) error {
//		v, err := dc.(*duckdbwasm.Conn).Version(ctx)
//		...
//	})
type Conn struct {
	mod    *module
	conn   uint32
	id     int32
	watchp uint32
}

var (
	_ driver.Conn               = (*Conn)(nil)
	_ driver.ConnBeginTx        = (*Conn)(nil)
	_ driver.ConnPrepareContext = (*Conn)(nil)
	_ driver.ExecerContext      = (*Conn)(nil)
	_ driver.QueryerContext     = (*Conn)(nil)
	_ driver.Pinger             = (*Conn)(nil)
	_ driver.Validator          = (*Conn)(nil)
	_ driver.NamedValueChecker  = (*Conn)(nil)
)

// watchSize is the size of the xo_watch of xo.cpp: the connection id, four
// bytes of padding and the deadline.
const watchSize = 16

// connect opens a connection to the database db.
func connect(ctx context.Context, mod *module, db uint32) (*Conn, error) {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	if err := mod.run(ctx, fnConnect, db, mod.scratch); err != nil {
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	c := &Conn{mod: mod, conn: mod.out(0), id: mod.flag()}
	w := make([]byte, watchSize)
	binary.LittleEndian.PutUint32(w, uint32(c.id))
	var err error
	if c.watchp, err = mod.alloc(ctx, w, false); err != nil {
		_, _ = mod.call(ctx, fnDisconnect, c.conn)
		return nil, err
	}
	return c, nil
}

// watch makes ctx stop the statement that the connection runs, and returns
// the function that stops that. c.mod.mu must be held when watch and the
// function it returns are called.
//
// A deadline goes into the module, which reads the clock itself between the
// tasks of a statement, so it works in a browser too. A cancellation sets a
// flag that the module asks the host for. In a browser nothing can set that
// flag while DuckDB runs. Each statement gets a flag of its own, so that a
// context that ends late cannot stop the next statement.
func (c *Conn) watch(ctx context.Context) func() {
	f := new(atomic.Bool)
	c.mod.flags.Store(c.id, f)
	deadline := deadlineMillis(ctx)
	c.setDeadline(deadline)
	if ctx.Done() == nil {
		return func() {}
	}
	stop := context.AfterFunc(ctx, func() { f.Store(true) })
	return func() {
		stop()
		if deadline != 0 {
			c.setDeadline(0)
		}
	}
}

// setDeadline writes the deadline of the next statement into the module.
func (c *Conn) setDeadline(ms int64) {
	if c.mod.m != nil {
		c.mod.m.write(c.watchp+8, binary.LittleEndian.AppendUint64(nil, uint64(ms)))
	}
}

// Close closes the connection. A second call does nothing.
func (c *Conn) Close() error {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if c.conn == 0 {
		return nil
	}
	conn := c.conn
	c.conn = 0
	c.mod.flags.Delete(c.id)
	if c.mod.m == nil {
		return nil
	}
	ctx := context.Background()
	_, err := c.mod.call(ctx, fnDisconnect, conn)
	c.mod.free(ctx, c.watchp)
	return err
}

// IsValid reports whether the connection can run a statement.
func (c *Conn) IsValid() bool {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	return c.check() == nil
}

// Ping reports an error if the connection is closed.
func (c *Conn) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.IsValid() {
		return driver.ErrBadConn
	}
	return nil
}

// CheckNamedValue takes the types that the driver binds itself, and returns
// driver.ErrSkip for the rest, so that database/sql converts them.
func (*Conn) CheckNamedValue(nv *driver.NamedValue) error {
	if nv.Name != "" {
		return ErrNamed
	}
	return checkValue(nv)
}

// check returns an error if the connection or its module is closed. c.mod.mu
// must be held.
func (c *Conn) check() error {
	if c.conn == 0 || c.mod.m == nil {
		return driver.ErrBadConn
	}
	return nil
}

// Prepare prepares a statement.
func (c *Conn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

// PrepareContext prepares the last statement of query. The statements before
// it run now, with no arguments, so that a script can make a table and then
// select from it.
func (c *Conn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.prepare(ctx, query)
}

// prepare prepares the last statement of query and runs the ones before it.
func (c *Conn) prepare(ctx context.Context, query string) (*Stmt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return nil, err
	}
	defer c.watch(ctx)()
	sql, err := c.mod.alloc(ctx, []byte(query), true)
	if err != nil {
		return nil, err
	}
	defer c.mod.free(ctx, sql)
	if err := c.mod.run(ctx, fnPrepare, c.conn, sql, uint32(len(query)), c.watchp, c.mod.scratch); err != nil {
		return nil, err
	}
	return &Stmt{c: c, stmt: c.mod.out(0), numInput: int(c.mod.out(1))}, nil
}

// ExecContext runs every statement of query. The arguments are bound to the
// last statement.
func (c *Conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	s, err := c.prepare(ctx, query)
	if err != nil {
		return nil, err
	}
	res, err := s.ExecContext(ctx, args)
	return res, errors.Join(err, s.Close())
}

// QueryContext runs every statement of query and returns the rows of the
// last one. The arguments are bound to the last statement.
func (c *Conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	s, err := c.prepare(ctx, query)
	if err != nil {
		return nil, err
	}
	rows, err := s.query(ctx, args, true)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return rows, nil
}

// AutoCommit reports whether the connection is outside a transaction. usql
// shows the state of the transaction in its prompt from this.
func (c *Conn) AutoCommit() bool {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if c.check() != nil {
		return true
	}
	v, err := c.mod.call(context.Background(), fnAutocommit, c.conn)
	return err != nil || v != 0
}

// Version returns the release of DuckDB, such as v2.0.1.
func (c *Conn) Version(ctx context.Context) (string, error) {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return "", err
	}
	return c.mod.version(ctx)
}

// result is the result of a statement.
type result struct {
	changes int64
}

// LastInsertId returns an error. DuckDB has no row id that an INSERT
// returns. Use INSERT ... RETURNING instead.
func (result) LastInsertId() (int64, error) {
	return 0, ErrLastInsertID
}

// RowsAffected returns the count of rows that the statement changed.
func (r result) RowsAffected() (int64, error) { return r.changes, nil }

// Stmt is a prepared statement.
type Stmt struct {
	c        *Conn
	stmt     uint32
	numInput int
}

var (
	_ driver.Stmt             = (*Stmt)(nil)
	_ driver.StmtExecContext  = (*Stmt)(nil)
	_ driver.StmtQueryContext = (*Stmt)(nil)
)

// Close frees the statement. A second call does nothing.
func (s *Stmt) Close() error {
	mod := s.c.mod
	mod.mu.Lock()
	defer mod.mu.Unlock()
	return s.finalize()
}

// finalize frees the statement. mod.mu must be held.
func (s *Stmt) finalize() error {
	if s.stmt == 0 || s.c.mod.m == nil {
		s.stmt = 0
		return nil
	}
	stmt := s.stmt
	s.stmt = 0
	_, err := s.c.mod.call(context.Background(), fnFinalize, stmt)
	return err
}

// NumInput returns the number of parameters.
func (s *Stmt) NumInput() int { return s.numInput }

// Exec runs the statement.
func (s *Stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), named(args))
}

// Query runs the statement.
func (s *Stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), named(args))
}

// ExecContext runs the statement and returns the count of rows it changed.
func (s *Stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mod := s.c.mod
	mod.mu.Lock()
	defer mod.mu.Unlock()
	res, err := s.execute(ctx, args)
	if err != nil {
		return nil, err
	}
	changes := int64(mod.out(1)) | int64(mod.out(2))<<32
	if _, err := mod.call(ctx, fnFreeResult, res); err != nil {
		return nil, err
	}
	return result{changes: changes}, nil
}

// QueryContext runs the statement and returns its rows.
func (s *Stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.query(ctx, args, false)
}

// query runs the statement. If own is true, the rows free the statement when
// they close.
func (s *Stmt) query(ctx context.Context, args []driver.NamedValue, own bool) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mod := s.c.mod
	mod.mu.Lock()
	defer mod.mu.Unlock()
	res, err := s.execute(ctx, args)
	if err != nil {
		return nil, err
	}
	if err := mod.run(ctx, fnColumns, res, mod.scratch); err != nil {
		_, _ = mod.call(ctx, fnFreeResult, res)
		return nil, err
	}
	cols, err := decodeColumns(mod.outBytes(0))
	if err != nil {
		_, _ = mod.call(ctx, fnFreeResult, res)
		return nil, err
	}
	return &Rows{s: s, own: own, res: res, cols: cols}, nil
}

// execute binds args and runs the statement to the end. The whole result is
// then in the module, and execute returns it. The array out holds the count
// of changed rows. mod.mu must be held.
func (s *Stmt) execute(ctx context.Context, args []driver.NamedValue) (uint32, error) {
	c := s.c
	if err := c.check(); err != nil {
		return 0, err
	}
	if s.stmt == 0 {
		return 0, ErrClosed
	}
	if len(args) != s.numInput {
		return 0, fmt.Errorf("binding %d arguments to %d parameters: %w", len(args), s.numInput, ErrArguments)
	}
	buf, err := encodeArgs(args)
	if err != nil {
		return 0, err
	}
	ptr, err := c.mod.alloc(ctx, buf, false)
	if err != nil {
		return 0, err
	}
	defer c.mod.free(ctx, ptr)
	if err := c.mod.run(ctx, fnBind, s.stmt, ptr, uint32(len(buf))); err != nil {
		return 0, err
	}
	defer c.watch(ctx)()
	if err := c.mod.run(ctx, fnExecute, s.stmt, c.watchp, c.mod.scratch); err != nil {
		return 0, err
	}
	return c.mod.out(0), nil
}

// named turns the values of the old interface into named values.
func named(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i, v := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return out
}
