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

- `memfs` that asks the loader for every file that DuckDB opens, and not only
  for the database, so that `sqlite_scan` and `ATTACH` reach any file of the
  program, from a database in memory too. Today they reach only files in the
  `memfs` of a database that the loader gave (D12, D14). The maintainers do
  not need it for `usql`. The module then calls Go while a statement runs, and
  in a browser a loader that waits on a promise blocks forever.
- Report to wazero that its compiler runs the exceptions of the module wrong,
  with a small module that shows it (D9). When it is fixed, the tests can use
  the compiler.
- Named arguments. DuckDB takes `$name`, and `CheckNamedValue` refuses a name.
- `read_csv`, `read_parquet` and `COPY` on files of the program. `memfs` of
  D12 serves only a database that the loader gives, and a database in memory
  has no file system.
- Values of the types that are text now, such as DECIMAL and LIST, as Go types.
- A build of the module to pure Go with `wasm2go`, with no runtime, and a
  benchmark of it against `duckdb-go`.
