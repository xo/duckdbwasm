# Testing

The tests run in two places. Both run the same tests of `driver_test.go`
and `url_test.go`.

## On wazero

```bash
go test -race -count=2 -timeout 20m ./...
```

This runs every test of the root module on the interpreter of wazero (D9). It
needs Go and nothing else. Each `sql.DB` instantiates the module, which takes
about 2 seconds, and longer under `-race`. The compiler of wazero is not used,
because it runs the exceptions of DuckDB wrong.

## In a browser

```bash
cd test && go test -count=1 ./...
```

`TestBrowser` builds the tests of the root package for `GOOS=js GOARCH=wasm`
and runs them in headless Chrome with chromedp. It runs the tests of
`url_test.go` a second time in a Worker, which downloads a file in another way
than a page (D15). The two servers of these tests run in the test, and one of
them refuses requests from a web page. `TestDemo` builds `cmd/demo`
with Go and with TinyGo, runs each in Chrome and compares the output (D5, D6).

The tests look for Chrome on the `PATH` under its usual names. If
`DUCKDBWASM_CHROME` names a Chrome, they use that one. With no Chrome they
skip. `TestDemo` skips TinyGo when `tinygo` is not on the `PATH`. The TinyGo
build takes about 40 seconds.

The harness is `test/testdata/index.html`. It loads `wasm_exec.js` from the
toolchain that built the program, runs the program and keeps what it prints.
With `worker=1` in the query, `test/testdata/worker.js` runs the program in a
Worker. `window.done`, `window.exitCode` and `window.output` are what chromedp reads.
The tests copy `wasm/duckdb.wasm` beside the page, because a browser build
fetches it (D13). `TestDemoWithoutTheModule` runs the demo without it and
expects an error that names the URL.

To watch a run by hand, build a program, copy the files into a directory and
serve it:

```bash
GOOS=js GOARCH=wasm go build -o /tmp/demo/demo.wasm ./test/cmd/demo
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" test/testdata/index.html wasm/duckdb.wasm /tmp/demo/
```

Then open `index.html?wasm=demo.wasm` from any static file server and read the
console.

## What the browser cannot test

A test that needs the file system of the repository, such as the tests in
`docs_test.go`, cannot run in a browser. A test that cancels a statement while
it runs cannot pass there, because nothing else runs while DuckDB runs. That
test is in `cancel_test.go`. `TestBrowser` runs only the tests of
`driver_test.go` and `url_test.go`. The page skips
`TestURLStopsAtTheDeadline`, because a download on the main thread has no time
limit.
