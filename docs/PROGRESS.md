# Progress

Where the work stands, so that a session that ended can resume.

## Done

- 2026-12-11: A prototype answered whether the official DuckDB-Wasm build can
  be used. It cannot, and the project builds DuckDB with zig (D3). The npm
  package `@duckdb/duckdb-wasm` imports 405 functions that only its own
  JavaScript gives, and wazero cannot run it.
- 2026-12-11: The first version of the driver. `wasm/build.sh` builds DuckDB
  2.0.1 with zig 0.17.1, and the driver runs it on wazero and in Chrome. Every
  test of `driver_test.go` passes in both places, and `cmd/demo` passes when Go
  and TinyGo build it.
- 2026-12-11: v0.1.0 is on GitHub and on the Go module proxy. The first run of
  CI passed all three jobs, and the tests in Chrome and both demos ran. `dburl`
  v0.60.0 names this driver for the scheme `duckdbwasm`.
- 2026-12-12: A browser build fetches the module at the first open and checks
  its SHA-256, so the module is not in the Go program (D13). `SetLoader` and
  `SetSaver` connect a database to a file, through a file system in memory in
  `xo.cpp` (D12). The `usql` session asked for both for the demo on
  `usql-site`, and the maintainers chose the design. `sqlite3wasm` has the
  same two changes.
- 2026-12-13: The module links `sqlite_scanner`, so DuckDB opens a SQLite
  file that the loader gives, read only (D14). The `usql` session asked for
  it for the demo. It adds 1.9 MB, and 0.7 MB with gzip.
- 2026-12-13: v0.3.0 failed on the `northwind.db` of the demo, because
  the SQLite that the extension ships, 3.38.1, reads no schema with a
  `RIGHT JOIN`. The extension is now built with SQLite 3.55.0 (D14). The
  demo file opens, and counts 830 orders, as DuckDB does on a computer.
  v0.3.1 has this change.
- 2026-12-16: v0.3.2 is released. It changes only the README, which gained the
  features and the keys of the DSN for the site of `dbimp`.
- 2026-12-25: `TestDeadlineStopsAStatement` failed under `-race` on a slow
  computer. A deadline does not stop DuckDB while it prepares a statement, and
  the first one takes 4 seconds or more there. The test now prepares the
  statement first, and measures only the run. v0.3.3 changed the query in place
  of that, which did not fix the test, and its release notes give the wrong
  reason. The driver of v0.3.3 is the same as in v0.3.2.
- 2026-12-26: DuckDB reads a file from an `http://` or `https://` URL, in a
  browser too (D15). The `usql` session asked for it for the demo. v0.4.0 has
  this change.
- `usql` links the driver only with the tag `duckdbwasm`, and only for
  `GOOS=js`. It never links the wazero build.

## Not done

- `docs/BACKLOG.md` lists the work that is not done.

## Found on the way

- The compiler of wazero v1.12.0 runs exceptions wrong. A query that throws
  inside the binder of DuckDB frees a bad pointer and traps. The interpreter
  of wazero runs the same module correctly, and starts in about 2 seconds,
  against 9 seconds for the compiler (D9). wazero has the report,
  wazero/wazero#2503, and the fix, wazero/wazero#2504, but no release has the
  fix.
- The first build of DuckDB with 12 jobs used over 10 GB of memory and was
  stopped. `build.sh` runs 6.
- In Chrome, a count over a cross join of 10 billion rows takes under a
  second, so a query that tests a deadline must be larger than that.
- wasm2go cannot translate the module yet. It reads only the older form of
  the exception instructions (`try`, `catch`, `delegate`), and not `try_table`.
  A module built with `-wasm-use-legacy-eh=true` gets further, and then fails
  its SSA check. The smallest module that fails holds a `try` whose
  `catch_all` does `rethrow`, inside a `catch` of a tag. C++ emits that for
  each handler with cleanup code. The fix is goccy/wasm2go#153, which wasm2go
  v0.9.1 has, from 2026-12-23. With the fix, the translation gets past that
  function, and then needs more than 10 GB of memory, so it did not finish
  here. Nobody tried v0.9.1 on the module yet.
- On wazero, the driver is 44 to 290 times slower than `duckdb-go` with one
  thread, on an AMD Ryzen 9 9950X. Opening a database takes 1.3 s against
  13 ms, a sum over a million rows takes 230 ms against 0.9 ms, and a scan of
  100,000 rows takes 815 ms against 12 ms. That is the interpreter of wazero
  (D9), and it is why that build is for the tests only.
