# D1. The browser runs DuckDB in its own engine and wazero is for tests

Status: Decided.

The package exists for a browser. The goal is an interactive `usql` tutorial
on `usql-site`, which a person opens in a web browser and uses there.

In a Go program built with `GOOS=js GOARCH=wasm`, the WebAssembly engine of the
browser runs DuckDB as a module of its own, next to the Go program. On every
other target, wazero runs the same module inside the Go program. That build is
for `go test ./...` and is not meant for production.

This is the design of `sqlite3wasm`, with DuckDB in place of SQLite. The
maintainers approved it on 2026-12-11, after a prototype showed that DuckDB
builds and runs this way.

## Reason

A Go program in a browser is already WebAssembly. If it runs DuckDB with
wazero, one WebAssembly program interprets another, and every query pays for
it. The engine of the browser compiles the module itself, so DuckDB runs at
the speed it has anywhere else in that browser.

wazero lets the tests run on any computer with no browser and no cgo.

## Rejected

- The official DuckDB-Wasm, the npm package `@duckdb/duckdb-wasm`. Its
  `duckdb-eh.wasm` is 36 MB and imports 405 functions of Emscripten, which
  only the JavaScript of the package supplies, in a Web Worker. A Go program
  can call that JavaScript, but wazero cannot run the module, so `go test`
  cannot test it. D3 builds DuckDB with zig instead.
- wazero in the browser. It is the cost that this decision avoids.
- `github.com/duckdb/duckdb-go`, the official Go driver. It needs cgo and does
  not build for a browser.
