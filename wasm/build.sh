#!/bin/bash

# build.sh builds wasm/duckdb.wasm from the source of a DuckDB release and
# xo.cpp with zig. The module is committed, so nobody needs zig to use the
# package. Run this after a change to a file in wasm/, to a flag below, or to
# the DuckDB release. See docs/WASM.md.
#
# The source is downloaded once into $DUCKDBWASM_CACHE, which defaults to
# $XDG_CACHE_HOME/duckdbwasm, and checked against its SHA-256. The build of
# DuckDB stays there too, so a second run builds only what changed. Set
# DUCKDBWASM_JOBS to the number of compilers that run at once. Each one can
# use over 1 GB of memory.

set -euo pipefail

SRC=$(realpath "$(dirname "${BASH_SOURCE[0]}")")

# The DuckDB release. Change both together. The hash is the SHA-256 of the
# tarball that GitHub serves for the tag, because DuckDB publishes no hash of
# it.
DUCKDB_VERSION=2.0.1
DUCKDB_SHA256=1deae9d4917bd069c46c25c6ddbe51a2ef06cc7c12e6a10132af4fa0fb834a14

# The extensions that are built in (D3).
EXTENSIONS="core_functions;json;parquet"

# The extension sqlite_scanner is not in the source of DuckDB (D14). These are
# the commits that DuckDB pins in .github/config/extensions/sqlite_scanner.cmake
# of the release above, and the SHA-256 of the tarballs that GitHub serves for
# them. Change them with the release.
SQLITE_EXT_COMMIT=ce0987fda4f6393231c6783ee32f72ab873a6d3e
SQLITE_EXT_SHA256=833acb8115e0e95fa06f6a186f1529f8ac5c9744b4e0ee4453c770cc4307c71c
CONNECTOR_COMMIT=c305670b5729cc6dbda8d395eeb63b4d1487c064
CONNECTOR_SHA256=34ec9b87023960e9286ce23351c926a21efff44ae137e5a1409ad2b3c6e365cf

# The SQLite that sqlite_scanner is built with, in place of the 3.38.1 that
# it ships. That release cannot read a file whose schema has a RIGHT or FULL
# JOIN (D14). The hash is the SHA3-256 that the download page of sqlite.org
# lists. sqlite3wasm builds the same release.
SQLITE_VERSION=3550000
SQLITE_YEAR=2026
SQLITE_SHA3=d1ae05ff834bde94ce8d795034d3727ea12fae09711b96703539ba580b824214

CACHE=${DUCKDBWASM_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/duckdbwasm}
JOBS=${DUCKDBWASM_JOBS:-6}
DUCKDB=$CACHE/duckdb-$DUCKDB_VERSION
BUILD=$CACHE/build-$DUCKDB_VERSION
ZIGLIB=$(zig env | sed -n 's/^ *\.lib_dir = "\(.*\)",$/\1/p')

# Every C and C++ file uses the standard exception instructions of
# WebAssembly, which wazero and the browsers run (D3).
EH=(-mexception-handling -fwasm-exceptions -mllvm -wasm-use-legacy-eh=false)
TARGET=(-target wasm32-wasi -O2)

mkdir -p "$CACHE" "$BUILD"

# fetch downloads the tarball $1 to $2, checks it against the SHA-256 $3 and
# unpacks it into the directory $4, without its top directory.
fetch() {
  curl -fsSL -o "$2" "$1"
  local sum
  if command -v sha256sum >/dev/null; then
    sum=$(sha256sum "$2" | cut -d' ' -f1)
  else
    sum=$(shasum -a 256 "$2" | cut -d' ' -f1)
  fi
  if [ "$sum" != "$3" ]; then
    echo "build.sh: the SHA-256 of $2 is $sum, not $3" >&2
    exit 1
  fi
  mkdir -p "$4"
  tar -xzf "$2" -C "$4" --strip-components=1
}

# Download and check the source.
if [ ! -f "$DUCKDB/CMakeLists.txt" ]; then
  fetch "https://github.com/duckdb/duckdb/archive/refs/tags/v$DUCKDB_VERSION.tar.gz" \
    "$CACHE/duckdb-$DUCKDB_VERSION.tar.gz" "$DUCKDB_SHA256" "$DUCKDB"
fi
SQLITE_EXT=$CACHE/duckdb-sqlite-$SQLITE_EXT_COMMIT
if [ ! -f "$SQLITE_EXT/database-connector/CMakeLists.txt" ]; then
  fetch "https://github.com/duckdb/duckdb-sqlite/archive/$SQLITE_EXT_COMMIT.tar.gz" \
    "$CACHE/duckdb-sqlite-$SQLITE_EXT_COMMIT.tar.gz" "$SQLITE_EXT_SHA256" "$SQLITE_EXT"
  fetch "https://github.com/duckdb/database-connector/archive/$CONNECTOR_COMMIT.tar.gz" \
    "$CACHE/database-connector-$CONNECTOR_COMMIT.tar.gz" "$CONNECTOR_SHA256" \
    "$SQLITE_EXT/database-connector"
  # The extension opens a local file through the file system of DuckDB only
  # in a build with Emscripten. This build has no files of its own either,
  # and a file that the loader gives is in memfs of xo.cpp (D12, D14).
  sed -i.orig 's/^#if defined(__EMSCRIPTEN__)$/#if defined(__EMSCRIPTEN__) || defined(__wasi__)/' \
    "$SQLITE_EXT/src/sqlite_duckdb_vfs_cache.cpp"
  grep -q 'defined(__wasi__)' "$SQLITE_EXT/src/sqlite_duckdb_vfs_cache.cpp"
fi

# Put the SQLite release above in place of the one that sqlite_scanner ships.
AMALGAMATION=$CACHE/sqlite-amalgamation-$SQLITE_VERSION
if [ ! -f "$AMALGAMATION/sqlite3.c" ]; then
  ZIP=$AMALGAMATION.zip
  curl -fsSL -o "$ZIP" "https://sqlite.org/$SQLITE_YEAR/sqlite-amalgamation-$SQLITE_VERSION.zip"
  # sha3sum is not on every system, and OpenSSL has SHA3-256 from 1.1.1.
  if command -v sha3sum >/dev/null; then
    SUM=$(sha3sum -a 256 "$ZIP" | cut -d' ' -f1)
  else
    SUM=$(openssl dgst -sha3-256 -r "$ZIP" | cut -d' ' -f1)
  fi
  if [ "$SUM" != "$SQLITE_SHA3" ]; then
    echo "build.sh: the SHA3-256 of $ZIP is $SUM, not $SQLITE_SHA3" >&2
    exit 1
  fi
  (cd "$CACHE" && unzip -oq "$ZIP")
fi
if ! cmp -s "$AMALGAMATION/sqlite3.c" "$SQLITE_EXT/src/sqlite/sqlite3.c"; then
  cp "$AMALGAMATION/sqlite3.c" "$AMALGAMATION/sqlite3.h" "$SQLITE_EXT/src/sqlite/"
fi

# Build libc++, libc++abi and libunwind with exceptions, from the sources that
# zig ships. The libc++ of zig for wasm32-wasi has none (D3). The list is the
# one zig uses, with cxa_exception.cpp and cxa_personality.cpp in place of
# cxa_noexception.cpp.
CXX=$BUILD/cxx
if [ ! -f "$CXX/libxocxx.a" ]; then
  mkdir -p "$CXX"
  LIBCXX=(algorithm any bind call_once charconv chrono error_category exception expected fstream
    functional hash ios ios.instantiations iostream locale memory memory_resource new new_handler
    new_helpers optional ostream print random random_shuffle regex ryu/d2fixed ryu/d2s ryu/f2s
    stdexcept string strstream system_error typeinfo valarray variant vector verbose_abort)
  LIBCXXABI=(abort_message cxa_aux_runtime cxa_default_handlers cxa_demangle cxa_exception
    cxa_exception_storage cxa_guard cxa_handlers cxa_personality cxa_vector cxa_virtual
    fallback_malloc private_typeinfo stdlib_exception stdlib_new_delete stdlib_stdexcept
    stdlib_typeinfo)
  FLAGS=("${TARGET[@]}" "${EH[@]}" -std=c++23 -fvisibility=hidden -DNDEBUG
    -D_LIBCPP_BUILDING_LIBRARY -D_LIBCXXABI_BUILDING_LIBRARY -DLIBCXX_BUILDING_LIBCXXABI
    -D_LIBCXXABI_HAS_NO_THREADS -DLIBCXXABI_USE_LLVM_UNWINDER
    -D_LIBCPP_DISABLE_VISIBILITY_ANNOTATIONS -D_LIBCXXABI_DISABLE_VISIBILITY_ANNOTATIONS
    -DLIBC_NAMESPACE=__llvm_libc_common_utils
    -I "$ZIGLIB/libcxx/src" -I "$ZIGLIB/libcxx/libc" -I "$ZIGLIB/libcxxabi/include"
    -I "$ZIGLIB/libunwind/include")
  for f in "${LIBCXX[@]}"; do
    zig c++ "${FLAGS[@]}" -c "$ZIGLIB/libcxx/src/$f.cpp" -o "$CXX/libcxx_${f//\//_}.o" &
  done
  for f in "${LIBCXXABI[@]}"; do
    zig c++ "${FLAGS[@]}" -c "$ZIGLIB/libcxxabi/src/$f.cpp" -o "$CXX/libcxxabi_$f.o" &
  done
  zig cc "${TARGET[@]}" "${EH[@]}" -fdeclspec -I "$ZIGLIB/libunwind/include" \
    -c "$ZIGLIB/libunwind/src/Unwind-wasm.c" -o "$CXX/libunwind.o" &
  zig cc -target wasm32-wasi -mexception-handling -c "$SRC/xo_tag.S" -o "$CXX/xo_tag.o" &
  wait
  zig ar rcs "$CXX/libxocxx.a" "$CXX"/*.o
fi

# CMake takes one program for each compiler, so these wrap zig.
BIN=$BUILD/bin
mkdir -p "$BIN"
printf '#!/bin/sh\nexec zig cc -target wasm32-wasi "$@"\n' >"$BIN/cc"
printf '#!/bin/sh\nexec zig c++ -target wasm32-wasi "$@"\n' >"$BIN/c++"
printf '#!/bin/sh\nexec zig ar "$@"\n' >"$BIN/ar"
printf '#!/bin/sh\nexec zig ranlib "$@"\n' >"$BIN/ranlib"
chmod +x "$BIN"/*

# Build DuckDB. Every option is explained in docs/WASM.md. Keep the two lists
# in step.
# The SQLite of sqlite_scanner gets no operating system layer of its own.
# xo_sqlite.c gives it one (D14).
SQLITE_FLAGS="-DSQLITE_OS_OTHER=1 -DSQLITE_THREADSAFE=0 -DSQLITE_OMIT_LOAD_EXTENSION"
printf 'duckdb_extension_load(sqlite_scanner SOURCE_DIR "%s")\n' "$SQLITE_EXT" >"$BUILD/extensions.cmake"
EMU="-D_WASI_EMULATED_MMAN -D_WASI_EMULATED_SIGNAL -D_WASI_EMULATED_PROCESS_CLOCKS -D_WASI_EMULATED_GETPID"
SHIMS="-I $SRC/include -include $SRC/include/xo_threads.h -include $SRC/include/xo_posix.h"
(set -x
cmake -G Ninja -S "$DUCKDB" -B "$BUILD/duckdb" \
  -DCMAKE_SYSTEM_NAME=Generic -DCMAKE_SYSTEM_PROCESSOR=wasm32 \
  -DCMAKE_C_COMPILER="$BIN/cc" -DCMAKE_CXX_COMPILER="$BIN/c++" \
  -DCMAKE_AR="$BIN/ar" -DCMAKE_RANLIB="$BIN/ranlib" \
  -DCMAKE_TRY_COMPILE_TARGET_TYPE=STATIC_LIBRARY -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_C_FLAGS="${EH[*]} $EMU $SQLITE_FLAGS" \
  -DCMAKE_CXX_FLAGS="$SHIMS ${EH[*]} $EMU" \
  -DOVERRIDE_GIT_DESCRIBE="v$DUCKDB_VERSION" \
  -DDISABLE_THREADS=1 -DDISABLE_EXTENSION_LOAD=1 -DENABLE_BUILTIN_HTTPLIB=OFF \
  -DBUILD_SHELL=0 -DBUILD_UNITTESTS=0 -DENABLE_SANITIZER=0 -DENABLE_UBSAN=0 \
  -DENABLE_JEMALLOC=0 -DEXPLICIT_EXCEPTIONS=1 \
  -DDUCKDB_CAPABILITIES=none \
  -DBUILD_EXTENSIONS="$EXTENSIONS" -DSTATICALLY_LINK_EXTENSIONS="$EXTENSIONS;sqlite_scanner" \
  -DDUCKDB_EXTENSION_CONFIGS="$BUILD/extensions.cmake" \
  -DSKIP_EXTENSIONS="icu;autocomplete;tpch;tpcds;delta;demo_capi;loader" >/dev/null
)
TARGETS=(duckdb_static sqlite_scanner_extension)
IFS=';' read -ra EXTS <<<"$EXTENSIONS"
for e in "${EXTS[@]}"; do
  TARGETS+=("${e}_extension")
done
ninja -C "$BUILD/duckdb" -j "$JOBS" "${TARGETS[@]}"

# Link the module.
OUT=$SRC/duckdb.wasm
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
LIBS=("$BUILD/duckdb/src/libduckdb_static.a"
  "$BUILD/duckdb/extension/sqlite_scanner/libsqlite_scanner_extension.a")
for e in "${EXTS[@]}"; do
  LIBS+=("$BUILD/duckdb/extension/$e/lib${e}_extension.a")
done
while IFS= read -r a; do
  LIBS+=("$a")
done < <(find "$BUILD/duckdb/third_party" -name '*.a' | sort)

(set -x
zig c++ "${TARGET[@]}" "${EH[@]}" -std=c++17 $EMU $SHIMS -I "$DUCKDB/src/include" \
  -c "$SRC/xo.cpp" -o "$TMP/xo.o"
zig cc "${TARGET[@]}" "${EH[@]}" $EMU -I "$DUCKDB/src/include" -I "$DUCKDB/extension/loader" \
  -c "$BUILD/duckdb/src/duckdb_static_extension_loader.c" -o "$TMP/loader.o"
zig cc "${TARGET[@]}" -c "$SRC/xo_posix.c" -o "$TMP/xo_posix.o"
zig cc "${TARGET[@]}" -D_WASI_EMULATED_PROCESS_CLOCKS -I "$SQLITE_EXT/src/sqlite" \
  -c "$SRC/xo_sqlite.c" -o "$TMP/xo_sqlite.o"
zig c++ "${TARGET[@]}" "${EH[@]}" -nostdlib++ -mexec-model=reactor \
  -Wl,--no-entry -Wl,--export=malloc -Wl,--export=free \
  -o "$TMP/duckdb.wasm" "$TMP/xo.o" "$TMP/loader.o" "$TMP/xo_posix.o" "$TMP/xo_sqlite.o" \
  -Wl,--start-group "${LIBS[@]}" "$CXX/libxocxx.a" -Wl,--end-group \
  -lwasi-emulated-mman -lwasi-emulated-signal -lwasi-emulated-process-clocks -lwasi-emulated-getpid
wasm-opt -O2 --strip-debug --strip-producers \
  --enable-bulk-memory --enable-nontrapping-float-to-int --enable-sign-ext \
  --enable-mutable-globals --enable-exception-handling --enable-reference-types \
  --enable-multivalue \
  -o "$OUT" "$TMP/duckdb.wasm"
)

ls -l "$OUT"
