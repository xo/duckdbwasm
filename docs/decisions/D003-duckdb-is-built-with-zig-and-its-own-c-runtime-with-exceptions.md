# D3. DuckDB is built with zig and its own C++ runtime with exceptions

Status: Decided. Amended by D13, D14 and D15.

`wasm/build.sh` downloads the source of a DuckDB release and builds it with
zig for `wasm32-wasi`, with no Emscripten. DuckDB runs on one thread, loads no
extension at run time, and has the extensions `core_functions`, `json` and
`parquet` built in. `wasm/duckdb.wasm` is the result, and it is committed.
`module.go` embeds it.

DuckDB reports every error with a C++ exception. The libc++ that zig ships for
`wasm32-wasi` has no exceptions, so the script builds libc++, libc++abi and
libunwind from the sources that zig ships, with exceptions on. Every file is
compiled with the standard exception instructions of WebAssembly,
`try_table` and `throw_ref`, which wazero and the current browsers run.

That libc++ also has no `std::mutex`, because it has no threads, and DuckDB
names one even with its threads off. `wasm/include/xo_threads.h` gives one
thread the types of `<mutex>`, `<shared_mutex>`, `<condition_variable>` and
`<thread>`. `wasm/include/xo_posix.h` and `wasm/xo_posix.c` give the few POSIX
names that WASI does not have.

`docs/WASM.md` gives every step and flag.

## Reason

The maintainers asked for DuckDB built the same way as SQLite in
`sqlite3wasm`. A prototype on 2026-12-11 built it, and the queries gave the
same results in Node and in wazero. The module is 37 MB, 9.1 MB with gzip and
5.7 MB with brotli, with three extensions in it. The official
`duckdb-eh.wasm` is 36 MB, 8.1 MB and 5.3 MB, with none.

The source of zig gives every piece of the runtime, so the build needs zig,
CMake, Ninja and Binaryen, and nothing else.

## Rejected

- The official DuckDB-Wasm. D1 gives the reason.
- `-fno-exceptions`. DuckDB cannot build or run without exceptions.
- The exception code of zig as it ships. Its libc++abi for `wasm32-wasi` has
  no `__cxa_throw`, and an object that adds one clashes with it. The script
  links with `-nostdlib++` and its own runtime instead.
- The old exception instructions, `try` and `catch`. wazero runs only the
  standard ones.
- `icu`, for time zones and collations. It makes the module much larger, and
  the tutorial does not need it yet. The maintainers can add it.
