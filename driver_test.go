package duckdbwasm_test

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/xo/duckdbwasm"
)

// These tests run the driver on the interpreter of wazero (D9). The test
// module runs the same statements in a browser (D5).

func openDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open(duckdbwasm.Name, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// files is a file system in memory for the Loader and the Saver.
type files struct {
	mu    sync.Mutex
	m     map[string][]byte
	saves []string
}

func (f *files) load(_ context.Context, name string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "/broken.duckdb" {
		return nil, fs.ErrPermission
	}
	data, ok := f.m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data, nil
}

func (f *files) save(_ context.Context, name string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[name] = data
	f.saves = append(f.saves, name)
	return nil
}

func (f *files) saved() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.saves)
}

// TestLoaderAndSaver is not parallel, because the Loader and the Saver are
// set for the whole process, and a test that runs alone runs before every
// parallel test.
func TestLoaderAndSaver(t *testing.T) {
	ctx := t.Context()
	f := &files{m: map[string][]byte{}}
	duckdbwasm.SetLoader(f.load)
	duckdbwasm.SetSaver(f.save)
	t.Cleanup(func() {
		duckdbwasm.SetLoader(nil)
		duckdbwasm.SetSaver(nil)
	})
	// A name with no file starts empty, and a change is saved.
	db := openDB(t, "/home/user/sales.duckdb")
	if _, err := db.ExecContext(ctx, `CREATE TABLE t (a INTEGER); INSERT INTO t VALUES (1), (2)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := f.saved(); !slices.Equal(got, []string{"/home/user/sales.duckdb"}) {
		t.Fatalf("expected one save of /home/user/sales.duckdb, got %q", got)
	}
	// The saved file loads again, and reading it saves nothing.
	db = openDB(t, "duckdbwasm:/home/user/sales.duckdb")
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM t`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("expected 2 rows in the saved database, got %d and %v", n, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// A database that is opened and not changed is not saved.
	db = openDB(t, "empty.duckdb")
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := f.saved(); len(got) != 1 {
		t.Fatalf("expected no save of an unchanged database, got %q", got)
	}
	// An error of the loader fails the open.
	if err := openDB(t, "broken.duckdb").PingContext(ctx); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected the error of the loader, got %v", err)
	}
}

// ordersDB is a SQLite file with the table orders, of three rows, the table
// customers, of two, and the view order_customers, which joins them with a
// RIGHT JOIN.
//
//go:embed testdata/orders.db
var ordersDB []byte

// TestSQLiteFileOpensReadOnly opens a SQLite file that the Loader gives, with
// the extension sqlite_scanner that the module links (D14). It is not
// parallel, for the reason that TestLoaderAndSaver gives.
func TestSQLiteFileOpensReadOnly(t *testing.T) {
	ctx := t.Context()
	f := &files{m: map[string][]byte{"/orders.db": ordersDB}}
	duckdbwasm.SetLoader(f.load)
	duckdbwasm.SetSaver(f.save)
	t.Cleanup(func() {
		duckdbwasm.SetLoader(nil)
		duckdbwasm.SetSaver(nil)
	})
	db := openDB(t, "/orders.db")
	var n int
	var total float64
	if err := db.QueryRowContext(ctx, `SELECT count(*), sum(total) FROM orders`).Scan(&n, &total); err != nil || n != 3 || total != 49.75 {
		t.Fatalf("expected 3 orders and 49.75, got %d, %v and %v", n, total, err)
	}
	// SQLite before 3.39 cannot read a schema with a RIGHT JOIN, such as the
	// one of the view order_customers.
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM order_customers WHERE name IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected 1 order with no customer in the view, got %d and %v", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_scan('/orders.db', 'orders')`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("expected 3 rows from sqlite_scan, got %d and %v", n, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO orders (customer, total) VALUES ('delta', 1)`); err == nil {
		t.Fatal("expected a write to a SQLite file to fail")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := f.saved(); len(got) != 0 {
		t.Fatalf("expected no save of a SQLite file, got %q", got)
	}
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	_, err := db.ExecContext(ctx, `CREATE TABLE t (
		i BIGINT, u UBIGINT, f DOUBLE, s VARCHAR, b BLOB, ok BOOLEAN, ts TIMESTAMP, d DATE,
		n INTEGER, m DECIMAL(10,2)
	)`)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 29, 6, 30, 0, 123456000, time.UTC)
	day := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	args := []any{
		int64(-1 << 62), uint64(1<<64 - 1), 3.25, "héllo\x00world", []byte{0, 1, 2, 255},
		true, at, day, nil, "12.50",
	}
	res, err := db.ExecContext(ctx, `INSERT INTO t VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Errorf("expected 1 changed row, got %d", n)
	}
	if _, err := res.LastInsertId(); !errors.Is(err, duckdbwasm.ErrLastInsertID) {
		t.Errorf("expected the LastInsertId error, got %v", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT * FROM t`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{
		"BIGINT", "UBIGINT", "DOUBLE", "VARCHAR", "BLOB", "BOOLEAN", "TIMESTAMP", "DATE",
		"INTEGER", "DECIMAL(10,2)",
	}
	for i, ct := range types {
		if ct.DatabaseTypeName() != names[i] {
			t.Errorf("column %d: expected the type %q, got %q", i, names[i], ct.DatabaseTypeName())
		}
	}
	if !rows.Next() {
		t.Fatalf("expected a row: %v", rows.Err())
	}
	got := make([]any, len(args))
	ptrs := make([]any, len(args))
	for i := range got {
		ptrs[i] = &got[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		t.Fatal(err)
	}
	for i, want := range args {
		if !reflect.DeepEqual(got[i], want) {
			t.Errorf("column %d: expected %#v, got %#v", i, want, got[i])
		}
	}
	if rows.Next() {
		t.Error("expected one row")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestManyChunks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	rows, err := db.QueryContext(ctx, `SELECT i, CASE WHEN i % 3 = 0 THEN NULL ELSE i::VARCHAR END FROM range(10000) t(i)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var n int64
	for rows.Next() {
		var i int64
		var s sql.NullString
		if err := rows.Scan(&i, &s); err != nil {
			t.Fatal(err)
		}
		if i != n || s.Valid != (i%3 != 0) || (s.Valid && s.String != strconv.FormatInt(i, 10)) {
			t.Fatalf("row %d: got %d and %#v", n, i, s)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n != 10000 {
		t.Errorf("expected 10000 rows, got %d", n)
	}
}

func TestConnectionsShareTheDatabase(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	a, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := a.ExecContext(ctx, `CREATE TABLE s AS SELECT 7 AS v`); err != nil {
		t.Fatal(err)
	}
	var v int
	if err := b.QueryRowContext(ctx, `SELECT v FROM s`).Scan(&v); err != nil || v != 7 {
		t.Fatalf("expected 7 from the second connection, got %d and %v", v, err)
	}
}

func TestExecRunsEveryStatement(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	_, err := db.ExecContext(ctx, `
		CREATE TABLE a (v INTEGER);
		INSERT INTO a VALUES (1);
		-- a comment
		INSERT INTO a VALUES (?), (?);
	`, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT sum(v) FROM a`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Errorf("expected 6, got %d", n)
	}
}

func TestErrorCarriesTheKind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `CREATE TABLE u (k INTEGER PRIMARY KEY); INSERT INTO u VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO u VALUES (1)`)
	if !errors.Is(err, duckdbwasm.ErrConstraint) {
		t.Fatalf("expected a constraint error, got %v", err)
	}
	for q, kind := range map[string]duckdbwasm.Kind{
		`SELEC 1`:            duckdbwasm.ErrParser,
		`SELECT * FROM nope`: duckdbwasm.ErrCatalog,
		`SELECT 'x'::INT`:    duckdbwasm.ErrConversion,
		`SELECT nope`:        duckdbwasm.ErrBinder,
	} {
		_, err := db.ExecContext(ctx, q)
		var e *duckdbwasm.Error
		if !errors.As(err, &e) || e.Kind != kind {
			t.Errorf("%s: expected a %s error, got %v", q, kind.Name(), err)
		}
	}
	_, err = db.ExecContext(ctx, `SELECT nope`)
	var e *duckdbwasm.Error
	if errors.As(err, &e) && e.ErrVerbose("") != "ERROR:  Binder: "+e.Message {
		t.Errorf("expected the verbose form, got %q", e.ErrVerbose(""))
	}
}

func TestDeadlineStopsAStatement(t *testing.T) {
	t.Parallel()
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	// The first connection instantiates the module, which is slow under
	// -race.
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A deadline does not stop DuckDB while it prepares a statement. The first
	// one takes 4 seconds or more under -race, so it is not part of the time
	// that the test measures.
	stmt, err := db.PrepareContext(t.Context(), `SELECT count(*) FROM range(1000000) a, range(1000000) b`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	var n int64
	err = stmt.QueryRowContext(ctx).Scan(&n)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the deadline error, got %v and %d", err, n)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the statement ran %v after its deadline", d)
	}
	// the connection still works
	if err := db.QueryRowContext(t.Context(), `SELECT 1`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected 1, got %d and %v", n, err)
	}
}

func TestTransactions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `CREATE TABLE r (v INTEGER)`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO r VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM r`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("expected no rows after the rollback, got %d and %v", n, err)
	}
	tx, err = db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO r VALUES (1)`); err == nil {
		t.Error("expected a write in a read only transaction to fail")
	}
	_ = tx.Rollback()
	if _, err := db.ExecContext(ctx, `INSERT INTO r VALUES (1)`); err != nil {
		t.Errorf("expected a write after the transaction to work: %v", err)
	}
	_, err = db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if !errors.Is(err, duckdbwasm.ErrIsolation) {
		t.Errorf("expected the isolation error, got %v", err)
	}
}

func TestAutoCommit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	auto := func() bool {
		var v bool
		_ = c.Raw(func(dc any) error {
			v = dc.(*duckdbwasm.Conn).AutoCommit()
			return nil
		})
		return v
	}
	if !auto() {
		t.Error("expected autocommit outside a transaction")
	}
	if _, err := c.ExecContext(ctx, `BEGIN TRANSACTION`); err != nil {
		t.Fatal(err)
	}
	if auto() {
		t.Error("expected no autocommit inside a transaction")
	}
}

func TestPreparedStatementRunsTwice(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	stmt, err := db.PrepareContext(ctx, `SELECT ?::BIGINT * 2, version()`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	for i := range int64(3) {
		var n int64
		var v string
		if err := stmt.QueryRowContext(ctx, i).Scan(&n, &v); err != nil {
			t.Fatal(err)
		}
		if n != i*2 || v != "v2.0.1" {
			t.Errorf("expected %d and v2.0.1, got %d and %q", i*2, n, v)
		}
	}
	if _, err := db.ExecContext(ctx, `SELECT ?::INTEGER`); !errors.Is(err, duckdbwasm.ErrArguments) {
		t.Errorf("expected the arguments error, got %v", err)
	}
	if _, err := db.ExecContext(ctx, `SELECT $a`, sql.Named("a", 1)); !errors.Is(err, duckdbwasm.ErrNamed) {
		t.Errorf("expected the named argument error, got %v", err)
	}
}

func TestExtensionsAreBuiltIn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "")
	var s string
	if err := db.QueryRowContext(ctx, `SELECT json_extract('{"a": [1, 2]}', '$.a[1]')::VARCHAR`).Scan(&s); err != nil || s != "2" {
		t.Errorf("expected 2 from json_extract, got %q and %v", s, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT string_agg(i::VARCHAR, ',' ORDER BY i) FROM range(3) t(i)`).Scan(&s); err != nil || s != "0,1,2" {
		t.Errorf("expected 0,1,2 from string_agg, got %q and %v", s, err)
	}
}

func TestSettingsApplyAtOpen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "?default_order=desc")
	var s string
	if err := db.QueryRowContext(ctx, `SELECT current_setting('default_order')`).Scan(&s); err != nil || s != "DESC" {
		t.Errorf("expected DESC, got %q and %v", s, err)
	}
	bad := openDB(t, "?no_such_setting=1")
	if err := bad.PingContext(ctx); err == nil {
		t.Error("expected an unknown setting to fail")
	}
}

func TestParseDSNRoundTrip(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in   string
		want duckdbwasm.Config
	}{
		{"", duckdbwasm.Config{}},
		{"duckdbwasm:", duckdbwasm.Config{}},
		{"tutorial", duckdbwasm.Config{Name: "tutorial"}},
		{"duckdbwasm:a b?threads=1&default_order=desc", duckdbwasm.Config{
			Name: "a b", Settings: map[string]string{"threads": "1", "default_order": "desc"},
		}},
	} {
		got, err := duckdbwasm.ParseDSN(tt.in)
		if err != nil {
			t.Fatalf("%q: %v", tt.in, err)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: expected %#v, got %#v", tt.in, tt.want, got)
		}
		again, err := duckdbwasm.ParseDSN(duckdbwasm.FormatDSN(got))
		if err != nil || !reflect.DeepEqual(again, got) {
			t.Errorf("%q: formatting and parsing gave %#v and %v", tt.in, again, err)
		}
	}
	if _, err := duckdbwasm.ParseDSN("?threads=1&threads=2"); !errors.Is(err, duckdbwasm.ErrRepeatedKey) {
		t.Errorf("expected the repeated key error, got %v", err)
	}
}

func FuzzParseDSN(f *testing.F) {
	for _, s := range []string{"", "a", "a?threads=1", "duckdbwasm:/b?x=y&z=w", "%zz"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, dsn string) {
		cfg, err := duckdbwasm.ParseDSN(dsn)
		if err != nil {
			return
		}
		again, err := duckdbwasm.ParseDSN(duckdbwasm.FormatDSN(cfg))
		if err != nil {
			t.Fatalf("%q: parsing the formatted name: %v", dsn, err)
		}
		if !reflect.DeepEqual(again, cfg) {
			t.Fatalf("%q: expected %#v, got %#v", dsn, cfg, again)
		}
	})
}
