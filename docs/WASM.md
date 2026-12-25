# The WebAssembly module

`wasm/duckdb.wasm` is DuckDB and `wasm/xo.cpp`, built by `wasm/build.sh` with
zig. It is committed. `machine_wazero.go` embeds it with `go:embed`, and a
browser build fetches it from a URL (D13). This document
says how it is built and what it holds (D3).

## Building it

You need zig, `wasm-opt` from Binaryen, CMake, Ninja, `curl`, `unzip`,
`sha256sum` or `shasum`, and `sha3sum` or `openssl`. The module was last built with zig 0.17.1. Run the script from
any directory:

```bash
wasm/build.sh
```

The script downloads the source tarball of the DuckDB release once into
`$DUCKDBWASM_CACHE`, which is `$XDG_CACHE_HOME/duckdbwasm` when the variable is
not set. The build stays in the same directory, so a second run builds only
what changed. The first run takes about half an hour.

`DUCKDBWASM_JOBS` sets how many compilers run at once, and the default is 6.
Each compiler can use over 1 GB of memory. More jobs than that used over 10 GB
in the first build, and the build was stopped.

The release is in two variables at the top of the script: `DUCKDB_VERSION` and
`DUCKDB_SHA256`. Change both together. DuckDB publishes no hash of the
tarball, so `DUCKDB_SHA256` is the SHA-256 of the tarball that GitHub served
when the release was added. The script stops if the download does not match
it.

The module in the repository is DuckDB 2.0.1. The script built it from the
download.

After a build, write the SHA-256 of the new module into `moduleSHA256` in
`module.go`. `sha256sum wasm/duckdb.wasm` prints it. Until then, every test
fails with `ErrChecksum`, because a browser build refuses a module that does
not match it (D13). Then run `go test ./...` and the browser tests of
`docs/TESTING.md`.

## The steps

1. Build libc++, libc++abi and libunwind from the sources that zig ships, with
   C++ exceptions on. The libc++ of zig for `wasm32-wasi` has no exceptions.
   The list of sources is the one zig uses, with `cxa_exception.cpp` and
   `cxa_personality.cpp` in place of `cxa_noexception.cpp`, and with
   `libunwind/src/Unwind-wasm.c` and `wasm/xo_tag.S`.
2. Configure DuckDB with CMake, with zig as the compiler, and build the
   targets `duckdb_static` and one `<name>_extension` for each extension.
3. Compile `xo.cpp`, `xo_posix.c`, `xo_sqlite.c` and the loader of the extensions that the
   build of DuckDB writes, `src/duckdb_static_extension_loader.c`.
4. Link everything with `-nostdlib++`, so that the libc++ of step 1 is the only
   one. Then run `wasm-opt -O2` with `--enable-exception-handling`.

## The flags

| Flag | Why |
| --- | --- |
| `-target wasm32-wasi` | zig ships the C library of WASI for this target. DuckDB needs a C and a C++ library. |
| `-mexception-handling -fwasm-exceptions -mllvm -wasm-use-legacy-eh=false` | DuckDB throws C++ exceptions. These flags emit the standard exception instructions (`try_table`, `throw_ref`), which wazero and every current browser run. |
| `-include xo_threads.h` | The libc++ of zig for this target has no threads, and so no `std::mutex`. DuckDB uses one even without threads. `wasm/include/xo_threads.h` gives one thread the types of `<mutex>`, `<shared_mutex>`, `<condition_variable>` and `<thread>`. |
| `-include xo_posix.h` | The POSIX names that DuckDB uses and WASI does not have, such as `getrlimit`. |
| `-D_WASI_EMULATED_MMAN` and the other three `_WASI_EMULATED_` names | The parts of POSIX that the C library of WASI emulates. The link adds the four `-lwasi-emulated-*` libraries. |
| `-mexec-model=reactor`, `-Wl,--no-entry` | The module is a library with no `main`. |
| `DISABLE_THREADS=1` | The module runs on one thread. One lock in Go serializes every call (D4). |
| `DISABLE_EXTENSION_LOAD=1` | The module cannot download an extension. |
| `BUILD_EXTENSIONS`, `STATICALLY_LINK_EXTENSIONS` | `core_functions`, `json` and `parquet` are built in, and `sqlite_scanner` is linked too (D14). |
| `DUCKDB_EXTENSION_CONFIGS` | Names `sqlite_scanner`, which is not in the source of DuckDB. `build.sh` downloads it at the commits that DuckDB pins, checks the SHA-256 of each tarball, and makes it open a file through the file system of DuckDB on `__wasi__` too (D14). |
| `SQLITE_OS_OTHER=1`, `SQLITE_THREADSAFE=0`, `SQLITE_OMIT_LOAD_EXTENSION` | `sqlite_scanner` is built with SQLite 3.55.0 in place of the 3.38.1 that it ships, which reads no schema with a `RIGHT JOIN`. That SQLite cannot build its unix layer for WASI. `wasm/xo_sqlite.c` gives it a default VFS that opens no file (D14). |
| `ENABLE_JEMALLOC=0`, `ENABLE_BUILTIN_HTTPLIB=OFF`, `DUCKDB_CAPABILITIES=none` | Nothing here can use them. The host downloads a URL (D15). |
| `EXPLICIT_EXCEPTIONS=1` | Exceptions stay on in every file of DuckDB. |
| `OVERRIDE_GIT_DESCRIBE` | The release that `version()` gives. The tarball holds no git history. Without it, `version()` gives `v2.0.0-dev0`. |

The module is 40 MB, 9.8 MB with gzip and 6.3 MB with brotli.

## The imports

The module imports four functions from `env`.

| Import | Type | wazero | Browser |
| --- | --- | --- | --- |
| `xo_now` | `() -> f64` | milliseconds since the Unix epoch | `Date.now` |
| `xo_interrupted` | `(i32) -> i32` | whether the statement of a connection is canceled | always 0 |
| `xo_http_get` | `(i32, i32, i32, i32) -> i32` | downloads a URL with `net/http` | downloads it with a synchronous `XMLHttpRequest` |
| `xo_http_body` | `(i32) -> ()` | copies the body into the module | the same |

`xo_http_get(url, len, timeout, out)` returns the HTTP status and writes the
length of the body. The host keeps the body until `xo_http_body(buf)`. A status
of 0 means that there is no answer, and the body is then the reason. The
timeout is in milliseconds, and 0 is none (D15).

It also imports the functions of `wasi_snapshot_preview1` that the C library
calls (D10). Both machines read the list from the module and give each one.
These do something:

| Function | What it does |
| --- | --- |
| `clock_time_get` | the wall clock in nanoseconds |
| `random_get` | random bytes, from `crypto/rand` or `crypto.getRandomValues` |
| `fd_write` | drops the bytes and says that it wrote them |
| `environ_get`, `environ_sizes_get`, `args_get`, `args_sizes_get` | an empty list |
| `fd_prestat_get` | `EBADF`, so the C library finds no open directory and no file |
| `fd_close`, `sched_yield` | nothing, and success |
| `proc_exit` | stops the module with an error |

Every other one returns `ENOSYS`. `machine_wazero.go` has the Go side and
`hostJS` in `machine_js.go` has the JavaScript side. Change both together.

## The exports

The Go side calls each export by the name in `fnNames` in `module.go`. Every
one takes and returns 32 bit integers (D2). `malloc` and `free` come from the
C library. The rest come from `xo.cpp`.

An export of `xo.cpp` returns 0 when it worked, 1 for an error and 2 when a
statement was stopped. `xo_errmsg` then returns the message. An export that
gives back more than one value writes them to the array `out`, which is in the
scratch area of `module.go`.

| Export | What it does |
| --- | --- |
| `xo_open(settings, len, path, plen, out)` | Opens a database with the settings, which are names and values that each end in a NUL. When `path` is 0, the database is in memory. Otherwise it is the file `path` in `memfs` (D12). |
| `xo_put_file(path, plen, buf, len)`, `xo_get_file(path, plen, out)` | Put a file in `memfs`, and give back the address and the length of its content (D12). |
| `xo_close(db)`, `xo_connect(db, out)`, `xo_disconnect(conn)` | Close the database, and open and close a connection. |
| `xo_prepare(conn, sql, len, watch, out)` | Runs every statement of `sql` but the last, and prepares the last. Writes the statement and its count of parameters. |
| `xo_bind(stmt, buf, len)` | Binds every argument of a statement from one buffer. |
| `xo_execute(stmt, watch, out)` | Runs a statement to the end. Writes the result, the count of changed rows in two halves, and whether the result has rows. |
| `xo_columns(result, out)` | Encodes the name, the type and the type byte of every column. |
| `xo_fetch(result, out)` | Encodes the next chunk of the result, up to 2048 rows, and writes its address, its length and its count of rows (D11). |
| `xo_free_result(result)`, `xo_finalize(stmt)` | Free a result and a statement. |
| `xo_autocommit(conn)`, `xo_version()`, `xo_errmsg()` | The state of the transaction, the release, and the last error. |

A value in a buffer is one type byte and its bytes. NULL is 0, a BOOLEAN is 1
and one byte, and a signed integer, an unsigned integer, a DOUBLE, a TIMESTAMP
in microseconds and a DATE in days are 2, 3, 4, 7 and 8, each with eight
bytes. VARCHAR and BLOB are 5 and 6, with a length in four bytes and the
bytes. Every number is little endian. A type with no byte of its own, such as
DECIMAL, a LIST or an infinite date, is text in the form that DuckDB prints.
`encodeArgs` and `decodeRow` in `types.go` are the Go side.

## Cancellation

`xo_prepare` and `xo_execute` run a statement one task at a time with the
pending API of DuckDB. Between two tasks they read the watch, which holds the
id of the connection and the deadline. The statement stops if its deadline
passed, or if `xo_interrupted` says that it is canceled. The deadline is in
the memory of the module, and the module reads the clock itself, so a deadline
works in a browser too. A download stops at the deadline too, but not on the
main thread of a page (D15). Nothing else stops DuckDB while it prepares a statement, so
a deadline that passes in that time takes effect when the statement runs.

A browser runs one thing at a time, and nothing can set the flag of a
cancellation while DuckDB runs. A context with a deadline stops a statement
there. A context that is only canceled stops nothing in a browser.
