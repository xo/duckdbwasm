# D12. A loader and a saver connect a database to a file

Status: Decided. Amends D4 and D10.

`duckdbwasm.SetLoader(load)` makes `load` the source of each database that has
a name. `load` has the type
`func(ctx context.Context, name string) ([]byte, error)`. The first connection
of each connector calls it once. The driver puts what it returns in a file
system in memory inside the module, and DuckDB opens it as a database file. A
nil result, or an error that matches `fs.ErrNotExist`, starts an empty
database file. Any other error fails the open. A database with no name, or a
program with no loader, stays in memory as before.

`duckdbwasm.SetSaver(save)` makes `save` the place where such a database is
written. `save` has the type
`func(ctx context.Context, name string, data []byte) error`. The connector
calls it in `Close`, which `database/sql` calls when the `DB` closes. `Close`
first closes the database, so that DuckDB writes all of it to its file. Then
it calls `save` with the file, only when the SHA-256 of the file differs from
the one after the open. An error of the saver is the error of `Close`.

The program that starts a client sets both from `main`, and never from
`init`. Each is one for the whole process. `name` is the name of the data
source name with one slash in front. A relative name is not resolved against
a directory, so the client passes an absolute name, such as
`/home/user/sales.duckdb`. In `usql`, `dburl` makes the name absolute.
`sqlite3wasm` has the same two functions (its D11).

`xo.cpp` holds the file system, `memfs`. It replaces the file system of
DuckDB only for a database that has a file, through `DBConfig::file_system`,
as `duckdb-wasm` does. Every path of that database goes to `memfs`: the
database, its WAL and its temporary files. `xo_put_file` puts the content in
before `xo_open`, and `xo_get_file` takes it out after `xo_close`.

## Reason

In the `usql` demo on `usql-site`, `ls` shows the files of the program, and a
database that `usql` opened by such a name was empty. A table that `usql`
created never reached a file. A loader and a saver make the file system of
the program the store of the database, and the client needs no change.

DuckDB reads and writes its own file format only through a file system. It
has no call that loads or dumps the bytes of a database, as
`sqlite3_deserialize` does. A file system in memory inside the module gives
DuckDB its file, and needs no file from the WASI host, so D10 still holds on
both machines.

The maintainers chose a loader for the whole process and absolute names over
a loader for each connector. Two `usql` commands of one page can run at once
from different directories, so a relative name has no single meaning. `usql`
opens a database through `sql.Open` and never sees a connector.

The check of the SHA-256 keeps a read from writing a file. A test shows that
DuckDB does not change an unchanged file when it closes.

## What it amends

D4 said that every database is in memory and that the name names nothing.
With a loader, the name names a file. D10 rejected a file system in memory
because the tutorial did not need one. It needs one now, and the WASI host
still gives no files.

## Rejected

- A loader for each connector, for the reasons above.
- `EXPORT DATABASE` and `IMPORT DATABASE` to move a database as CSV or
  Parquet. They need a file system too, and lose the file format of DuckDB.
- `memfs` for every database, with or without a name. A database in memory
  needs no file, and the change touches every test.
