<div align="center">
  <a href="#about" title="About">About</a> |
  <a href="#installing" title="Installing">Installing</a> |
  <a href="#features" title="Features">Features</a> |
  <a href="#using" title="Using">Using</a> |
  <a href="#dsn" title="DSN">DSN</a> |
  <a href="#how-it-works" title="How it works">How it works</a> |
  <a href="#testing" title="Testing">Testing</a> |
  <a href="#documents" title="Documents">Documents</a> |
  <a href="#related-projects" title="Related projects">Related projects</a> |
  <a href="#contributing" title="Contributing">Contributing</a>
</div>

<br/>

[![Unit Tests][duckdbwasm-ci-status]][duckdbwasm-ci]
[![Go Reference][goref-duckdbwasm-status]][goref-duckdbwasm]
[![Releases][release-status]][releases]
[![Discord Discussion][discord-status]][discord]

[duckdbwasm-ci]: https://github.com/xo/duckdbwasm/actions/workflows/test.yml "Test CI"
[duckdbwasm-ci-status]: https://github.com/xo/duckdbwasm/actions/workflows/test.yml/badge.svg "Test CI"
[goref-duckdbwasm]: https://pkg.go.dev/github.com/xo/duckdbwasm "Go Reference"
[goref-duckdbwasm-status]: https://pkg.go.dev/badge/github.com/xo/duckdbwasm.svg "Go Reference"
[release-status]: https://img.shields.io/github/v/release/xo/duckdbwasm?display_name=tag "Latest Release"
[releases]: https://github.com/xo/duckdbwasm/releases "Releases"
[discord]: https://discord.gg/WDWAgXwJqN "Discord Discussion"
[discord-status]: https://img.shields.io/discord/829150509658013727.svg?label=Discord&logo=Discord&colorB=7289da&style=flat-square "Discord Discussion"

# About

`duckdbwasm` is a `database/sql` driver for [DuckDB][duckdb] that needs no
cgo. DuckDB is built for WebAssembly with [zig][zig]. A browser build fetches
the module at the first open, and every other build embeds it in the
package.

It is made for Go programs that run in a web browser. In a program built with
`GOOS=js GOARCH=wasm`, the WebAssembly engine of the browser runs DuckDB next
to the Go program. No WebAssembly runs inside other WebAssembly. The first
user is an interactive tutorial for [`usql`][usql] on
[`usql-site`][usql-site].

On every other target, [wazero][wazero] runs the same module inside the Go
program, with its interpreter. That build exists so that `go test ./...` runs
on any computer. It is slow, and it is not meant for production. For DuckDB in
a Go program outside a browser, use [`duckdb-go`][duckdb-go].

The module holds the extensions `core_functions`, `json`, `parquet` and
`sqlite_scanner`. It is 40 MB, and 9.8 MB with gzip. With the loader of
[Using](#using), DuckDB opens a SQLite file read only, as it does on a
computer (D14).

# Features

The driver has these features:

- Transactions. DuckDB has one isolation level, snapshot. A read-only
  transaction refuses a statement that writes.
- Configuration options. Each key of the DSN sets a configuration option of
  DuckDB.
- A loader and a saver. `SetLoader` and `SetSaver` read a database file from
  a store, and write it back when it changed.
- SQLite files. The loader can give a SQLite file, which DuckDB opens read
  only.
- JSON and Parquet. The module holds the extensions `json` and `parquet`.
- Files on the web. `read_csv`, `read_json` and `read_parquet` read an
  `http://` or `https://` URL, in a browser too.
- More than one statement in a query. The arguments bind to the last one.
- Cancellation. A context that ends stops a long statement, in a browser too.
- The browser build. A program built with `GOOS=js GOARCH=wasm` fetches the
  module and runs it in the WebAssembly engine of the browser.
- TinyGo. The package builds with TinyGo.

# Installing

```sh
go get github.com/xo/duckdbwasm
```

The only dependency is wazero, and a browser build does not link it. You need
neither zig nor a C compiler. The built module is in the repository.

A program built for a browser fetches the module from the URL `duckdb.wasm`,
relative to the page, at the first open. Copy the module of the version that
`go.mod` requires beside the page:

```sh
cp "$(go list -m -f '{{.Dir}}' github.com/xo/duckdbwasm)/wasm/duckdb.wasm" site/
```

To fetch it from another URL, call `duckdbwasm.SetModuleURL(url)` from `main`
before the first open. The driver checks the SHA-256 of the module before it
runs it, so a module of another version fails the open with `ErrChecksum`. A
fetch that fails returns `ErrFetch` and the URL. Serve the module with gzip,
which makes it 9.8 MB.

# Using

```go
import (
	"database/sql"

	_ "github.com/xo/duckdbwasm"
)

db, err := sql.Open("duckdbwasm", "")
```

Every database is in memory, and every connection of one `sql.DB` uses the
same database. The [DSN](#dsn) section has the keys.

Placeholders are `?` or `$1`. A query can hold more than one statement. The
statements before the last one run with no arguments, and the arguments bind
to the last one. An error from DuckDB is a `*duckdbwasm.Error` with its kind,
and `errors.Is(err, duckdbwasm.ErrConstraint)` tests the kind. DuckDB has no
row id for an INSERT, so `LastInsertId` returns an error. Use `RETURNING`.
[`docs/INTERFACES.md`](docs/INTERFACES.md) has the mapping of types.

To make a file system the store of databases that have a name, call
`SetLoader` and `SetSaver` from `main`. The first connection of each `sql.DB`
opens what the loader gives as a DuckDB database file. When the `sql.DB`
closes, the saver gets the file if it changed. Each is one for the whole
process, so the client passes an absolute name, such as
`/home/user/sales.duckdb`. Without a loader, the name names nothing:

```go
duckdbwasm.SetLoader(func(ctx context.Context, name string) ([]byte, error) {
	return os.ReadFile(name)
})
duckdbwasm.SetSaver(func(ctx context.Context, name string, data []byte) error {
	return os.WriteFile(name, data, 0o644)
})
```

A query can read a file from a URL that starts with `http://` or `https://`.
The driver downloads the whole file once for each statement (D15):

```sql
SELECT count(*) FROM read_csv('https://example.com/data.csv');
```

In a browser, the server of the file must allow requests from a web page, with
the header `Access-Control-Allow-Origin` (CORS). A page on `https` cannot read
an `http` URL. Run the program in a Worker, because a download blocks the main
thread of a page, and a deadline does not stop it there.

`Conn.AutoCommit` says whether the connection is outside a transaction, and
`Conn.Version` returns the release of DuckDB. Reach them through
`sql.Conn.Raw`.

A context with a deadline stops a long statement, in a browser too. Do not
open the first connection from a function that JavaScript calls, such as an
event handler, because it waits for the browser to fetch and compile the
module.

# DSN

A DSN (data source name) has this form:

```text
[duckdbwasm:][name][?key=value&...]
```

The scheme `duckdbwasm:` is optional. The name is optional too. When a loader
is set, the name names the file that the loader gives. Without a loader, the
name names nothing.

Each key of the query is a [configuration option][duckdb-config] of DuckDB,
and the database opens with it. These are some keys that the module accepts:

| Key | Value | Default |
| --- | --- | --- |
| `default_order` | The order of `ORDER BY` with no direction, `asc` or `desc` | `asc` |
| `default_null_order` | Where `NULL` sorts, such as `nulls_first` or `nulls_last` | `nulls_last` |
| `memory_limit` | The most memory that DuckDB uses, such as `256MB` | 3.1 GiB in this module |
| `enable_external_access` | `false` stops DuckDB from reading and writing files, and from reading URLs | `true` |

A key can appear only once, and a key that repeats is an error,
`ErrRepeatedKey`. DuckDB refuses a key that it does not know when the first
connection opens. A key that needs an extension that the module does not
hold, such as `TimeZone`, fails too. For example:

```text
duckdbwasm:tutorial?default_order=desc&memory_limit=256MB
```

`ParseDSN` returns a `Config`, and `FormatDSN` writes one back.

# How it works

`wasm/duckdb.wasm` is DuckDB with a small C++ layer, `wasm/xo.cpp`, over the C
API of DuckDB. zig builds it with the standard exception instructions of
WebAssembly, which every current browser and wazero run. The module imports
four functions of its own and the WASI functions of the C library. The driver
gives these from Go on wazero and from JavaScript in a browser. The WASI host
gives no files. A database that the loader gives is a file in a file system
in memory inside `xo.cpp` (D12).

The driver reaches the module through one of two files, chosen by the `js`
build tag. `machine_wazero.go` calls it with wazero. `machine_js.go` fetches
the module, checks it and compiles it with `WebAssembly.compile`, and calls it
with `syscall/js`.
The rest of the driver is the same for both. One call and one copy move a
chunk of up to 2048 rows. [`docs/WASM.md`](docs/WASM.md) has the build, the
flags, the imports and the exports.

# Testing

```bash
go test ./...
cd test && go test ./...
```

The first command runs the tests on wazero. The second runs the same tests in
headless Chrome with [chromedp][chromedp], and runs a small program built by Go
and by TinyGo in Chrome. [`docs/TESTING.md`](docs/TESTING.md) has the details.

# Documents

| To do this | Read |
| --- | --- |
| Build the module, or change a flag, an import or an export | [`docs/WASM.md`](docs/WASM.md) |
| Run the tests, on wazero or in a browser | [`docs/TESTING.md`](docs/TESTING.md) |
| See which interfaces the driver implements and how it maps types | [`docs/INTERFACES.md`](docs/INTERFACES.md) |
| Find out why something is the way it is | [`docs/decisions/README.md`](docs/decisions/README.md) |
| Find work that is known and not done | [`docs/BACKLOG.md`](docs/BACKLOG.md) |
| See where the work stands | [`docs/PROGRESS.md`](docs/PROGRESS.md) |

There are 15 decisions so far.

# Related projects

- [`usql`][usql] is a universal command line client for SQL databases. It is
  the program that the browser tutorial runs.
- [`usql-site`][usql-site] is the website of `usql`, which will hold the
  tutorial.
- [`sqlite3wasm`][sqlite3wasm] is the same kind of driver for SQLite, and this
  driver follows its layout.
- [`dburl`][dburl] parses database URLs for `usql`.
- [`dbimp`][dbimp] holds the `xo` drivers for databases with an HTTP
  interface.
- [`duckdb-go`][duckdb-go] is the official Go driver of DuckDB, with cgo.
- [DuckDB-Wasm][duckdb-wasm] is the official WebAssembly build of DuckDB for
  JavaScript. D3 says why this driver does not use it.
- [wazero][wazero] runs WebAssembly in Go with no cgo.
- [zig][zig] builds the module.
- [chromedp][chromedp] drives Chrome for the browser tests.

# Contributing

Read [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`AGENTS.md`](AGENTS.md). Ask
questions on [Discord][discord].

[duckdb]: https://duckdb.org
[duckdb-go]: https://github.com/duckdb/duckdb-go
[duckdb-config]: https://duckdb.org/docs/stable/configuration/overview "DuckDB configuration"
[duckdb-wasm]: https://github.com/duckdb/duckdb-wasm
[zig]: https://ziglang.org
[wazero]: https://wazero.io
[chromedp]: https://github.com/chromedp/chromedp
[usql]: https://github.com/xo/usql
[usql-site]: https://github.com/xo/usql-site
[sqlite3wasm]: https://github.com/xo/sqlite3wasm
[dburl]: https://github.com/xo/dburl
[dbimp]: https://github.com/xo/dbimp
