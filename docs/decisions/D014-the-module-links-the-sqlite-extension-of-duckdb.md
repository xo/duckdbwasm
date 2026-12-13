# D14. The module links the SQLite extension of DuckDB

Status: Decided. Amends D3.

The module links the extension `sqlite_scanner` statically, next to
`core_functions`, `json` and `parquet`. `build.sh` downloads it from
`duckdb/duckdb-sqlite`, with its submodule `database-connector`, at the
commits that DuckDB 2.0.1 pins in
`.github/config/extensions/sqlite_scanner.cmake`, and checks the SHA-256 of
each tarball. The extension adds 1.9 MB to `duckdb.wasm`, and 0.7 MB with
gzip.

With it, DuckDB opens a SQLite file that the loader gives as its database
(D12), and `sqlite_scan` and `ATTACH ... (TYPE sqlite)` read a file in the
file system of that database. A SQLite file is read only. A write fails, and
the saver is not called.

The build changes two things in the extension:

- The extension opens a local file through the file system of DuckDB only
  when `__EMSCRIPTEN__` is defined. `build.sh` adds `__wasi__` to that one
  condition. On any other build, the extension opens the file with the unix
  layer of SQLite, which reads no file here.
- The SQLite of the extension, release 3.38.1, cannot build its unix layer
  for WASI. `build.sh` compiles it with `SQLITE_OS_OTHER`, and
  `wasm/xo_sqlite.c` registers a default VFS that opens no file. The
  extension asks that VFS only for the time and random bytes.

## Reason

The maintainers of `usql` asked for it. In the demo on `usql-site`,
`usql dk:northwind.db` on a SQLite file failed, because DuckDB tried to load
the extension, and this build loads no extension at run time (D3). On a
computer, DuckDB downloads the extension, so the browser did not match.

The extension already has a path that reads a file through the file system of
DuckDB, for `duckdb-wasm`, and that path is read only. So the extension reads
the bytes in `memfs` as DuckDB reads its own file, and needs no file from the
WASI host (D10).

## What it amends

D3 built in `core_functions`, `json` and `parquet`. The module now has a
fourth extension, which is not in the source of DuckDB.

## Rejected

- Writes to a SQLite file. The path through the file system of DuckDB is
  read only, and the unix layer of SQLite needs real files.
- An extension that loads at run time. The build has no loader of extensions
  (D3), and a browser cannot download and link one.
- Defining `__EMSCRIPTEN__` for the extension. Other code reads it too, and
  it is not true of this build.
