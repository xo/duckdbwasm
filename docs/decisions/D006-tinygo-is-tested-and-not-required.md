# D6. TinyGo is tested and not required

Status: Proposed.

The package builds with TinyGo for `-target wasm` with no change. The browser
machine of D2 uses `syscall/js` and `go:embed`, which TinyGo has. `TestDemo` in
the `test` module builds `cmd/demo` with Go and with TinyGo and runs each in
Chrome. It skips TinyGo when it is not installed.

## Reason

The maintainers asked for TinyGo in `sqlite3wasm` if it works, and said that
it is not necessary. The same holds here. The module of DuckDB is far larger
than the Go program, so TinyGo saves less of the download than it does for
SQLite.

A TinyGo program in a browser does not end while a goroutine of `database/sql`
waits, so `cmd/demo` calls `os.Exit` when it is done.

## Rejected

- Linking DuckDB into the TinyGo program with cgo. The C++ code then builds
  differently for each toolchain, and the Go build cannot share it.
