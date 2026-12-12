# D13. A browser build fetches the module and checks its SHA-256

Status: Decided. Amends D3.

A program built with `GOOS=js GOARCH=wasm` does not embed `wasm/duckdb.wasm`.
The first open fetches the module from a URL and compiles it. Every later open
uses the compiled module. The program sets the URL with
`duckdbwasm.SetModuleURL` from `main`, before the first open. The default is
`duckdb.wasm`, which the browser resolves against the URL of the page. The
site copies `wasm/duckdb.wasm` of the required version of the module beside
the page. The file stays at that path, so `go list -m -f {{.Dir}}` finds it.

Only `machine_wazero.go` embeds the module, so the wazero build works as it
did. `module.go` holds `moduleSHA256`, the SHA-256 of `wasm/duckdb.wasm`. The
browser build checks the fetched bytes against it before it compiles them.
The wazero build checks the embedded bytes at the first open, so every test
fails when the constant and the file do not match.

A fetch that fails returns an error that matches `ErrFetch` and names the
URL. Bytes that do not match return an error that matches `ErrChecksum`. A
failure is not kept, so the next open tries again. `sqlite3wasm` does the same
(its D10).

## Reason

The `usql` demo on `usql-site` links `sqlite3wasm` and `duckdbwasm`. With both
modules embedded, `main.wasm` is 94.9 MB, and GitHub Pages refuses a file over
100 MB. The module of DuckDB is 37 MB of that, and most visitors never open
DuckDB. A fetch on the first open costs only the visitors who use it.

The bytes come from outside the program, so the program checks them. A
SHA-256 in the program ties the program to one exact module, and the module
to one exact release of `xo.cpp`, whose exports the Go side calls.

The check needs the bytes in Go, so the browser build uses `fetch` and
`WebAssembly.compile`, and not `WebAssembly.compileStreaming`. A program that
embeds no module is also much smaller. The TinyGo demo of the tests builds
and runs in 7 seconds, against 74 with the module embedded.

## What it amends

D3 had `module.go` embed the module, so a program needed no other file. A
browser build now needs the module beside the page.

## Rejected

- A build tag that leaves out the embed, and embedding as the default. The
  maintainers chose one way for every browser build, so that a site never
  carries a module that it fetches too.
- `WebAssembly.compileStreaming`, which is faster, but gives Go no bytes to
  check.
- `crypto.subtle.digest` in the browser. It works only in a secure context,
  and the Go hash works in every page.
