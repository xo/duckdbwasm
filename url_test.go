package duckdbwasm_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xo/duckdbwasm"
)

// These tests read files from a URL (D15). On wazero they start a server of
// their own. A browser cannot start one, so the test module starts two and
// names them with these flags.
var (
	webURL    = flag.String("web-url", "", "the URL of a server that serves testdata/web to a web page")
	closedURL = flag.String("closed-url", "", "the URL of a server that refuses a request from a web page")
)

// webServer returns the URL of a server that serves testdata/web. The path
// /count is a CSV file with the number of times that it was read, and the
// path /slow answers after 30 seconds. The test module has the same server.
func webServer(t *testing.T) string {
	t.Helper()
	if *webURL != "" {
		return *webURL
	}
	if runtime.GOOS == "js" {
		t.Skip("the flag -web-url is not set")
	}
	var count atomic.Int64
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir("testdata/web")))
	mux.HandleFunc("/count", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "n\n%d\n", count.Add(1))
	})
	mux.HandleFunc("/slow", func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestURLReadsAFile(t *testing.T) {
	t.Parallel()
	url := webServer(t)
	db := openDB(t, "")
	for _, tt := range []struct {
		name, from string
		want       string
	}{
		{"csv", `read_csv('URL/rows.csv')`, "3 row 3"},
		{"no function", `'URL/rows.csv'`, "3 row 3"},
		{"no extension and a query", `read_csv('URL/query?f=a*&b=[1]&c={d}')`, "3 row 3"},
		{"a list", `read_csv(['URL/rows.csv', 'URL/more.csv'])`, "5 row 5"},
		{"gzip", `read_csv('URL/rows.csv.gz')`, "3 row 3"},
		{"a byte order mark", `read_csv('URL/mark.csv')`, "1 été"},
		{"json", `read_json('URL/rows.json')`, "3 row 3"},
		{"parquet", `read_parquet('URL/rows.parquet')`, "3 row 3"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got string
			q := `SELECT count(*) || ' ' || max(b) FROM ` + strings.ReplaceAll(tt.from, "URL", url)
			if err := db.QueryRowContext(t.Context(), q).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

// TestURLIsReadOnceInAStatement also shows that no statement gets the content
// that an earlier one read.
func TestURLIsReadOnceInAStatement(t *testing.T) {
	t.Parallel()
	url := webServer(t)
	db := openDB(t, "")
	db.SetMaxOpenConns(1)
	stmt, err := db.PrepareContext(t.Context(), `SELECT n FROM read_csv('`+url+`/count')`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	var first int
	if err := stmt.QueryRowContext(t.Context()).Scan(&first); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 3; i++ {
		var n int
		if err := stmt.QueryRowContext(t.Context()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != first+i {
			t.Errorf("expected read %d, got %d", first+i, n)
		}
	}
}

func TestURLErrors(t *testing.T) {
	t.Parallel()
	url := webServer(t)
	closed := *closedURL
	reason := "(CORS)"
	if closed == "" {
		srv := httptest.NewServer(http.NotFoundHandler())
		closed = srv.URL
		srv.Close()
		reason = "sending the request"
	}
	db := openDB(t, "")
	for _, tt := range []struct {
		name, query string
		kind        error
		want        []string
	}{
		{"not found", `FROM read_csv('` + url + `/none.csv')`, duckdbwasm.ErrHTTP, []string{url + "/none.csv", "the status 404"}},
		{"refused", `FROM read_csv('` + closed + `/rows.csv')`, duckdbwasm.ErrHTTP, []string{closed + "/rows.csv", reason}},
		{"a write", `COPY (SELECT 1) TO '` + url + `/new.csv'`, duckdbwasm.ErrNotImplemented, []string{url + "/new.csv", "a URL is read only"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := db.ExecContext(t.Context(), tt.query)
			if !errors.Is(err, tt.kind) {
				t.Fatalf("expected the kind %v, got %v", tt.kind, err)
			}
			for _, s := range tt.want {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("expected the error to hold %q, got %v", s, err)
				}
			}
		})
	}
}

func TestURLNeedsExternalAccess(t *testing.T) {
	t.Parallel()
	url := webServer(t)
	db := openDB(t, "?enable_external_access=false")
	if _, err := db.ExecContext(t.Context(), `FROM read_csv('`+url+`/rows.csv')`); !errors.Is(err, duckdbwasm.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}
}

// TestURLStopsAtTheDeadline cannot pass on the main thread of a page, where a
// download has no time limit.
func TestURLStopsAtTheDeadline(t *testing.T) {
	t.Parallel()
	url := webServer(t)
	db := openDB(t, "")
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := db.ExecContext(ctx, `FROM read_csv('`+url+`/slow')`); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the deadline error, got %v", err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("the statement ran for %v", d)
	}
}

// TestURLWithALoader reads a URL from a database that the Loader gives, which
// has a file system of its own. It also sets the option of httpfs that a
// script can hold. It is not parallel, for the reason that
// TestLoaderAndSaver gives.
func TestURLWithALoader(t *testing.T) {
	url := webServer(t)
	f := &files{m: map[string][]byte{}}
	duckdbwasm.SetLoader(f.load)
	t.Cleanup(func() { duckdbwasm.SetLoader(nil) })
	db := openDB(t, "/home/user/url.duckdb")
	var n int
	if err := db.QueryRowContext(t.Context(), `SET force_download = true;
		CREATE TABLE t AS FROM read_csv('`+url+`/rows.csv');
		SELECT count(*) FROM t`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("expected 3 rows, got %d and %v", n, err)
	}
}
