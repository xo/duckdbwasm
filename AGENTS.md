# duckdbwasm

`duckdbwasm` is a `database/sql` driver for DuckDB that needs no cgo. DuckDB
is built for WebAssembly with zig. In a Go program built for a browser, the
engine of the browser fetches that module, checks its SHA-256 and runs it next
to the Go program (D13). On every other target, wazero runs it inside the Go program, and that
build is for the tests only (D1).

The purpose is an interactive `usql` tutorial on `usql-site`, which runs in a
web browser. It is the sibling of `sqlite3wasm`, which does the same for
SQLite. Read `docs/PROGRESS.md` for where the work stands.

## Standing rules

These hold in every `xo` repository, for every coding agent.

1. Stage changes for review. Commit and push only when a maintainer says so.
2. Load the `simple-english` skill before you write any text that a person
   reads: a document, a code comment, an error message or a commit message.
   Follow it for that text.
3. Load the `go-pedantry` skill before you write or review Go code. Follow it
   where it does not conflict with a rule in this file. A rule here wins.
4. Never put a `Claude-Session:` line, or any other claude.ai session link or ID,
   in a commit message, a pull request, an issue, a release note or a comment.

`CLAUDE.md` holds one line that imports this file, so that Claude Code and
every other agent read the same rules. Write a rule here and never there.

## Hard rules

Each rule is here because breaking it is costly and a reviewer will not
always see it.

1. No cgo. `CGO_ENABLED=0 go build ./...` must pass, and so must
   `GOOS=js GOARCH=wasm go build ./...`.
2. The root module imports the standard library and wazero, and nothing else.
   chromedp and every other test tool go in the `test` module. Add nothing
   without asking the maintainers. `depguard` holds this (D7).
3. Only `machine_wazero.go` and `machine_js.go` carry a build constraint, and
   it is `!js` or `js`. Every other file is the same on every target, so the
   tests of the root test both machines. Do not branch on an operating system
   anywhere else (D2).
4. Never call into the module without `module.mu` held. DuckDB is built with
   its threads off, and the lock is the only thing that makes it safe (D4).
5. Every export that Go calls takes and returns 32 bit integers. A 64 bit
   integer goes through memory. A browser cannot pass one as a number (D2).
6. Keep the calls into the module per chunk of rows to one. A call through
   JavaScript costs far more than a call inside wazero. Change the encoding in
   `wasm/xo.cpp` and `types.go` together (D11).
7. A change to a file in `wasm/` is not done until `wasm/duckdb.wasm` is built
   again and committed with it, `moduleSHA256` in `module.go` holds its new
   SHA-256, and the browser tests pass. The module is what users run, not the
   C++ file (D3, D13).
8. A NULL is `nil`. Never turn it into a zero value.
9. Return `driver.ErrBadConn` only when the statement did not run. A context
   that ends returns `context.Canceled` or `context.DeadlineExceeded`.
10. The context comes first and is named `ctx`. Library code makes a context
    only where `database/sql` gives none, and `.golangci.yml` names those
    files.
11. The tests run on the interpreter of wazero. Do not switch to its compiler
    until wazero runs the exceptions of DuckDB correctly (D9).
12. Do not decide an open question alone. The questions are in
    [`docs/BACKLOG.md`](docs/BACKLOG.md). Ask the maintainers.

## Layout

| File | Holds |
| --- | --- |
| `duckdbwasm.go` | the package comment, the driver name and its registration |
| `dsn.go` | `Config`, `ParseDSN` and `FormatDSN` |
| `connector.go` | the connector, which owns one module and one database (D4) |
| `storage.go` | the loader and the saver, which connect a database to a file (D12) |
| `conn.go` | connections, statements and results |
| `rows.go` | result sets and the column metadata |
| `tx.go` | transactions |
| `types.go` | the encoding of arguments and chunks, and the mapping of types |
| `errors.go` | the error type, the kinds of DuckDB error and the errors of the driver |
| `module.go` | the SHA-256 and the URL of the module, the table of exports and the lock |
| `machine_wazero.go`, `machine_js.go` | the two ways to call the module, and the WASI host of each (D2, D10) |
| `wasm/` | `build.sh`, `xo.cpp` with the file systems of D12 and D15, the shims of D3, `xo_sqlite.c` of D14 and the built `duckdb.wasm` |
| `*_test.go` in the root | the tests of the driver and the tests that keep the documents true |
| `test/` | a module of its own with the browser tests and `cmd/demo` (D5, D6) |

## Which document to read

A document that is not in this table does not exist.

| To do this | Read |
| --- | --- |
| Learn what the project is and how to use it | [`README.md`](README.md) |
| Send a change as a person | [`CONTRIBUTING.md`](CONTRIBUTING.md) |
| Build the module, or change a flag, an extension or an export | [`docs/WASM.md`](docs/WASM.md) |
| Run the tests, on wazero or in a browser | [`docs/TESTING.md`](docs/TESTING.md) |
| See which interfaces the driver implements and how it maps types | [`docs/INTERFACES.md`](docs/INTERFACES.md) |
| Find out why something is the way it is | [`docs/decisions/README.md`](docs/decisions/README.md) |
| Find work that is known and not done | [`docs/BACKLOG.md`](docs/BACKLOG.md) |
| Resume after a session ended | [`docs/PROGRESS.md`](docs/PROGRESS.md) |
| Write a layout or a design like a driver of `dbimp` | the `dbimp` repository, or ask its session |

Only `README.md`, `AGENTS.md`, `CLAUDE.md` and `CONTRIBUTING.md` belong in the
root. Every other document goes in `docs/`, and in the table above and the
table in `README.md`.

## Decisions

Every decision is a file in `docs/decisions/`, named `D<nnn>-<title>.md`. It
opens with its number, its title and its status, and it gives the reason and
what was rejected. There are 15 decisions so far. Add the row to the index in
`docs/decisions/README.md` when you add a file, and
`TestTheDecisionIndexIsComplete` fails if you forget. Never write "see D<n> of
another project" in place of a reason.

## Go conventions

- Format with `gofmt`. Lint with `golangci-lint`. The configuration is
  `default: all` and each disabled linter has its reason beside it.
- Wrap an error with `%w`. Write the message in lower case, starting with a
  gerund, as in `opening the connection: %w`.
- A sentinel error is a constant of a defined type, `DriverError` or `Kind`.
- Use the `Context` form of every `database/sql` call.

## Running the checks

```bash
gofmt -l . && go vet ./... && CGO_ENABLED=0 go build ./... && GOOS=js GOARCH=wasm go vet ./... && go test -race -count=2 -timeout 20m ./...
golangci-lint run ./... && GOOS=js GOARCH=wasm golangci-lint run ./...
(cd test && gofmt -l . && go vet ./... && go test -count=1 ./... && golangci-lint run ./...)
```

The `test` module is separate, and `./...` in the root does not reach it.

`gofmt -l .` prints nothing when the code is formatted. CI runs the tests with
`-count=2`.

Run every check before you commit, and stop at the first one that fails. Join
the commands with `&&`, and do not pipe a check through `tail`, because the
pipe hides its exit status. Push only when a maintainer says so, and only
after the checks pass here.

## Skills

The two skills are committed as copies under `.agents/skills` and
`.claude/skills`, and `skills-lock.json` names where they came from (D8).
`TestSkillsAreCopies` fails on a link and on a difference between the folders.
