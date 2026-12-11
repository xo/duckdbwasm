package duckdbwasm_test

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestCancelStopsAStatement is not in driver_test.go, because a browser runs
// one goroutine at a time and nothing can cancel a statement while it runs
// there. The browser tests run only the tests of driver_test.go.
func TestCancelStopsAStatement(t *testing.T) {
	t.Parallel()
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	var n int64
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM range(1000000) a, range(1000000) b`).Scan(&n)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected the cancel error, got %v and %d", err, n)
	}
}
