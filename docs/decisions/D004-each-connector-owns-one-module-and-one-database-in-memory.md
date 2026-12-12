# D4. Each connector owns one module and one database in memory

Status: Proposed. Amended by D12.

A `Connector`, which `sql.Open` makes once for each `sql.DB`, instantiates the
module at its first connection, opens one DuckDB database in memory in it, and
frees both in `Close`. Every connection of that connector is a DuckDB
connection to that database, so every connection sees the same tables. A lock
serializes every call into the module.

The name of the DSN names nothing on disk. The module has no files (D10), so
every database is in memory.

## Reason

`database/sql` keeps a pool of connections, and DuckDB already shares one
database among its connections. One database for each connector gives the
pool one set of tables, which is what a caller of `sql.Open` expects.

DuckDB is built with its threads off, so one lock for each module is the whole
locking design.

## Rejected

- One module for each connection. Then no two connections share a table.
- One module for the process. Then two `sql.DB` values share every table, and
  the package holds state that its caller does not own.
- The memdb names of `sqlite3wasm`. DuckDB shares a database among its
  connections without them.
