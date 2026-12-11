# Backlog

Work that is known and not done, and the questions that are open. Do not
decide an open question on your own. Ask the maintainers.

## Open questions

- Whether the driver imports `github.com/xo/dbimp` for its option type, its
  value kinds and its contract tests, as the other `xo` drivers do (D7).
- Whether `usql` links the wazero build at all, or only the browser build
  under a build constraint. That is a decision for `usql`.
- Whether the browser runs DuckDB in a Worker. A long statement blocks the
  page while it runs, and only a Worker avoids that.
- Whether the module keeps `parquet`, which is a large part of its 37 MB, and
  whether it adds `icu` for time zones and collations.
- Whether the module is built with `-Oz` in place of `-O2`, which makes it
  smaller and slower.

## Work

- Report to wazero that its compiler runs the exceptions of the module wrong,
  with a small module that shows it (D9). When it is fixed, the tests can use
  the compiler.
- Named arguments. DuckDB takes `$name`, and `CheckNamedValue` refuses a name.
- A file system in memory, so that `read_csv`, `read_parquet` and `COPY` can
  read bytes that a page fetched (D10).
- A loader that gives a database its starting content, as `Preload` does in
  `sqlite3wasm`.
- Values of the types that are text now, such as DECIMAL and LIST, as Go types.
- A build of the module to pure Go with `wasm2go`, with no runtime, and a
  benchmark of it against `duckdb-go`.
