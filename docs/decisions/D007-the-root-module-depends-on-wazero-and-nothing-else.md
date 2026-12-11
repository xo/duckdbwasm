# D7. The root module depends on wazero and nothing else

Status: Proposed.

The root module imports the standard library and
`github.com/tetratelabs/wazero`. A browser build does not link wazero, because
only `machine_wazero.go` imports it. `depguard` in `.golangci.yml` holds the
list.

The other `xo` drivers import `github.com/xo/dbimp` for shared types and
options. This one does not yet. Whether it does is an open question in
`docs/BACKLOG.md`.

## Reason

The maintainers asked for minimal dependencies in the root of `sqlite3wasm`,
and this project follows it. A program that imports the driver for a browser
downloads every byte it links.

## Rejected

- Importing `dbimp` now. The maintainers decide this.
