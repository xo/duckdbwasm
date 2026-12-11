# D11. One call returns a chunk of rows

Status: Proposed.

DuckDB returns a result in chunks of up to 2048 rows. `xo_fetch` encodes one
whole chunk into memory of the module in one call, and `types.go` decodes it
row by row as `database/sql` asks. A value is a type byte and its bytes, as in
`sqlite3wasm`.

## Reason

A call through JavaScript costs far more than a call inside wazero, so the
number of calls sets the speed in the browser. `sqlite3wasm` makes one call for
each row, because SQLite steps one row at a time. DuckDB already has a whole
chunk, so one call for each chunk costs less.

## Rejected

- One call for each row, as in `sqlite3wasm`. It makes up to 2048 times as
  many calls.
- Arrow, which DuckDB can write. The Go side needs an Arrow reader, which
  is a dependency that D7 does not allow.
