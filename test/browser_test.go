package test

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestBrowser builds the tests of the root package for js/wasm and runs them
// in headless Chrome. They are the same tests that go test ./... runs on
// wazero, so a statement that passes there and fails in a browser is a fault
// of the browser build (D5). The test is skipped when no Chrome is found.
// Set DUCKDBWASM_CHROME to the path of a Chrome to choose one.
func TestBrowser(t *testing.T) {
	chrome := findChrome(t)
	dir := t.TempDir()
	build(t, "..", "test.wasm", "go", "test", "-c", "-o", filepath.Join(dir, "test.wasm"), "github.com/xo/duckdbwasm")
	copyFile(t, filepath.Join(goroot(t, "go"), "lib", "wasm", "wasm_exec.js"), filepath.Join(dir, "wasm_exec.js"))
	copyFile(t, filepath.Join("testdata", "index.html"), filepath.Join(dir, "index.html"))
	copyFile(t, filepath.Join("testdata", "worker.js"), filepath.Join(dir, "worker.js"))
	copyFile(t, filepath.Join("..", "wasm", "duckdb.wasm"), filepath.Join(dir, "duckdb.wasm"))
	servers := []string{"-web-url=" + webServer(t, true), "-closed-url=" + webServer(t, false)}
	run := func(tests ...string) []string {
		return append([]string{"-test.v", "-test.run", "^(" + strings.Join(tests, "|") + ")$"}, servers...)
	}
	urlTests := rootTests(t, "url_test.go")
	t.Run("page", func(t *testing.T) {
		// The main thread of a page has no time limit for a download.
		args := append(run(append(rootTests(t, "driver_test.go"), urlTests...)...), "-test.skip", "^TestURLStopsAtTheDeadline$")
		if code := runPage(t, chrome, dir, "test.wasm", args, true, false); code != 0 {
			t.Errorf("the tests exited with %d", code)
		}
	})
	// A Worker downloads a file in another way than a page (D15).
	t.Run("worker", func(t *testing.T) {
		if code := runPage(t, chrome, dir, "test.wasm", run(urlTests...), true, true); code != 0 {
			t.Errorf("the tests exited with %d", code)
		}
	})
}

// webServer returns the URL of the server that url_test.go of the root package
// describes. If open is true, it lets a web page of another server read it.
func webServer(t *testing.T, open bool) string {
	t.Helper()
	var count atomic.Int64
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir(filepath.Join("..", "testdata", "web"))))
	mux.HandleFunc("/count", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		_, _ = fmt.Fprintf(w, "n\n%d\n", count.Add(1))
	})
	mux.HandleFunc("/slow", func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if open {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// demoOutput is what cmd/demo prints for its script.
const demoOutput = "1\n2\n" +
	"1\talpha\t2026-11-29 06:00:00 +0000 UTC\n" +
	"2\tbeta\t<nil>\n" +
	"true\t4\t2\n"

// TestDemo builds cmd/demo with Go and with TinyGo and runs each in Chrome.
// TinyGo is skipped when it is not installed. A TinyGo build links the same
// module, and is a third of the size of a Go build (D6).
func TestDemo(t *testing.T) {
	chrome := findChrome(t)
	for _, tool := range []string{"go", "tinygo"} {
		t.Run(tool, func(t *testing.T) {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skipf("%s is not installed", tool)
			}
			dir := t.TempDir()
			out := filepath.Join(dir, "demo.wasm")
			cmd := []string{"go", "build", "-o", out, "./cmd/demo"}
			execJS := filepath.Join(goroot(t, "go"), "lib", "wasm", "wasm_exec.js")
			if tool == "tinygo" {
				cmd = []string{"tinygo", "build", "-target", "wasm", "-no-debug", "-o", out, "./cmd/demo"}
				execJS = filepath.Join(goroot(t, "tinygo"), "targets", "wasm_exec.js")
			}
			build(t, ".", "demo.wasm", cmd...)
			copyFile(t, execJS, filepath.Join(dir, "wasm_exec.js"))
			copyFile(t, filepath.Join("testdata", "index.html"), filepath.Join(dir, "index.html"))
			copyFile(t, filepath.Join("..", "wasm", "duckdb.wasm"), filepath.Join(dir, "duckdb.wasm"))
			var output strings.Builder
			code := runPage(t, chrome, dir, "demo.wasm", nil, false, false, &output)
			if code != 0 {
				t.Fatalf("the demo exited with %d:\n%s", code, output.String())
			}
			if got := output.String(); got != demoOutput {
				t.Errorf("expected\n%s\ngot\n%s", demoOutput, got)
			}
		})
	}
}

// TestDemoWithoutTheModule runs cmd/demo on a page that has no duckdb.wasm
// beside it. The open fails with an error that names the URL (D13).
func TestDemoWithoutTheModule(t *testing.T) {
	chrome := findChrome(t)
	dir := t.TempDir()
	build(t, ".", "demo.wasm", "go", "build", "-o", filepath.Join(dir, "demo.wasm"), "./cmd/demo")
	copyFile(t, filepath.Join(goroot(t, "go"), "lib", "wasm", "wasm_exec.js"), filepath.Join(dir, "wasm_exec.js"))
	copyFile(t, filepath.Join("testdata", "index.html"), filepath.Join(dir, "index.html"))
	var output strings.Builder
	if code := runPage(t, chrome, dir, "demo.wasm", nil, false, false, &output); code == 0 {
		t.Fatalf("expected the demo to fail, and it exited with 0:\n%s", output.String())
	}
	const want = "fetching the module from duckdb.wasm: status 404"
	if got := output.String(); !strings.Contains(got, want) {
		t.Errorf("expected the output to hold %q, got\n%s", want, got)
	}
}

// rootTests returns the names of the tests in the file name of the root
// package. The tests of driver_test.go and url_test.go run in a browser. The
// others read the repository, which a browser cannot reach, or cancel a
// statement.
func rootTests(t *testing.T, name string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", name), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && strings.HasPrefix(fd.Name.Name, "Test") {
			names = append(names, fd.Name.Name)
		}
	}
	if len(names) == 0 {
		t.Fatalf("%s holds no test", name)
	}
	return names
}

// findChrome returns the path of Chrome, or skips the test.
func findChrome(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("DUCKDBWASM_CHROME"); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "headless-shell", "chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	t.Skip("no Chrome found. Set DUCKDBWASM_CHROME to run the browser tests")
	return ""
}

// build runs a build command with GOOS=js and GOARCH=wasm in the directory
// in, and names what it builds as name in an error.
func build(t *testing.T, in, name string, cmd ...string) {
	t.Helper()
	c := exec.CommandContext(t.Context(), cmd[0], cmd[1:]...)
	c.Dir = in
	c.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("building %s: %v\n%s", name, err, out)
	}
}

// goroot returns the root of the toolchain that tool names, which is go or
// tinygo.
func goroot(t *testing.T, tool string) string {
	t.Helper()
	key := "GOROOT"
	if tool == "tinygo" {
		key = "TINYGOROOT"
	}
	out, err := exec.CommandContext(t.Context(), tool, "env", key).Output()
	if err != nil {
		t.Fatalf("reading %s from %s: %v", key, tool, err)
	}
	return strings.TrimSpace(string(out))
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// failLine is a line of go test -v output that reports a failure.
var failLine = regexp.MustCompile(`^\s*--- FAIL|^FAIL|^panic:`)

// runPage serves dir, opens index.html in Chrome with args for the Go
// program wasm, waits for the program to exit and returns its exit code. If
// worker is true, the program runs in a Worker and not on the page. If
// verbose is true, it logs each line of the output and reports each line of
// go test output that names a failure. Each line also goes to every writer
// in to.
func runPage(t *testing.T, chrome, dir, wasm string, args []string, verbose, worker bool, to ...io.Writer) int {
	t.Helper()
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	argv, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	page := srv.URL + "/index.html?wasm=" + url.QueryEscape(wasm) + "&args=" + url.QueryEscape(string(argv))
	if worker {
		page += "&worker=1"
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome))
	actx, cancel := chromedp.NewExecAllocator(t.Context(), opts...)
	defer cancel()
	ctx, cancel := chromedp.NewContext(actx)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	if err := chromedp.Do(ctx, chromedp.Navigate(page)); err != nil {
		t.Fatalf("opening %s in Chrome: %v", page, err)
	}
	poll := chromedp.Poll[bool](`window.done === true`, chromedp.WithPollingInterval(100*time.Millisecond))
	if _, err := chromedp.Run(ctx, poll); err != nil {
		output, _ := chromedp.Run(ctx, chromedp.Evaluate[[]string](`window.output`))
		t.Fatalf("running %s in Chrome: %v\n%s", page, err, strings.Join(output, "\n"))
	}
	output, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`window.output`))
	if err != nil {
		t.Fatalf("reading the output of %s: %v", page, err)
	}
	code, err := chromedp.Run(ctx, chromedp.Evaluate[int](`window.exitCode ?? 0`))
	if err != nil {
		t.Fatalf("reading the exit code of %s: %v", page, err)
	}
	for _, line := range output {
		for _, w := range to {
			_, _ = io.WriteString(w, line+"\n")
		}
		if !verbose {
			continue
		}
		for l := range strings.SplitSeq(line, "\n") {
			if failLine.MatchString(l) {
				t.Error(l)
			} else {
				t.Log(l)
			}
		}
	}
	return code
}
