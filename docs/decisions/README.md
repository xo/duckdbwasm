# Decisions

Every decision this project made is a file in this folder, one per decision,
named by its number and its title. This table is the index. Find the number
here, then open the file.

Each file opens with its status. "Decided" means a maintainer chose it.
"Proposed" means an agent or a peer session suggested it and no maintainer
has confirmed it. A decision that changes an earlier one says so in its
status. It writes "Amends" and the number. The earlier one says it back, with
"Amended by" and the number. Read the status before the decision.

A new decision gets the next number and a file of its own. Add its row here.
`TestTheDecisionIndexIsComplete` fails when a decision has no row or a row is
wrong, and it prints the row to add.

| # | Decision | Status |
| --- | --- | --- |
| [D1](D001-the-browser-runs-duckdb-in-its-own-engine-and-wazero-is-for-tests.md) | The browser runs DuckDB in its own engine and wazero is for tests | Decided |
| [D2](D002-one-driver-over-two-machines-chosen-by-the-js-build-tag.md) | One driver over two machines chosen by the js build tag | Proposed |
| [D3](D003-duckdb-is-built-with-zig-and-its-own-c-runtime-with-exceptions.md) | DuckDB is built with zig and its own C++ runtime with exceptions | Decided. Amended by D13, D14 and D15 |
| [D4](D004-each-connector-owns-one-module-and-one-database-in-memory.md) | Each connector owns one module and one database in memory | Proposed. Amended by D12 |
| [D5](D005-the-browser-tests-run-in-chrome-with-chromedp-from-the-test-module.md) | The browser tests run in Chrome with chromedp from the test module | Decided |
| [D6](D006-tinygo-is-tested-and-not-required.md) | TinyGo is tested and not required | Proposed |
| [D7](D007-the-root-module-depends-on-wazero-and-nothing-else.md) | The root module depends on wazero and nothing else | Proposed |
| [D8](D008-agents-md-holds-the-rules-and-the-skills-are-copies.md) | AGENTS.md holds the rules and the skills are copies | Decided |
| [D9](D009-the-tests-run-on-the-interpreter-of-wazero.md) | The tests run on the interpreter of wazero | Proposed |
| [D10](D010-the-module-gets-a-small-wasi-host-with-no-files.md) | The module gets a small WASI host with no files | Proposed. Amended by D12 and D15 |
| [D11](D011-one-call-returns-a-chunk-of-rows.md) | One call returns a chunk of rows | Proposed |
| [D12](D012-a-loader-and-a-saver-connect-a-database-to-a-file.md) | A loader and a saver connect a database to a file | Decided. Amends D4 and D10 |
| [D13](D013-a-browser-build-fetches-the-module-and-checks-its-sha-256.md) | A browser build fetches the module and checks its SHA-256 | Decided. Amends D3 |
| [D14](D014-the-module-links-the-sqlite-extension-of-duckdb.md) | The module links the SQLite extension of DuckDB | Decided. Amends D3 |
| [D15](D015-a-url-is-a-file-that-the-host-downloads.md) | A URL is a file that the host downloads | Proposed. Amends D3 and D10 |
