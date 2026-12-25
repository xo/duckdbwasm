# D10. The module gets a small WASI host with no files

Status: Proposed. Amended by D12 and D15.

The C library of the module is the one of WASI that zig ships, so the module
imports functions from `wasi_snapshot_preview1`. Each machine gives the module
the same small set of them. The clock, random bytes and writes to standard
error work. Every call that opens, reads or lists a file returns an error, as
on a system with no files.

`machine_wazero.go` gives them in Go. `machine_js.go` gives them in a small
piece of JavaScript, so that a call from the module does not cross into Go.

## Reason

`sqlite3wasm` has its own file layer and imports nothing from WASI. DuckDB has
a much wider file layer, and replacing it is a project of its own. Every
database is in memory (D4), so a file is never needed.

The set is the same on both machines, so a test on wazero tells the truth
about the browser.

## Rejected

- `wasi_snapshot_preview1` of wazero, which gives real files. The browser has
  none, so the two machines differ.
- A file system in memory. The tutorial does not need one yet. A page can load
  data with SQL. The backlog holds it.
