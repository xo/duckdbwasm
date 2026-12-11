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

# Download and check the source.
if [ ! -f "$DUCKDB/CMakeLists.txt" ]; then
  TAR=$CACHE/duckdb-$DUCKDB_VERSION.tar.gz
  curl -fsSL -o "$TAR" "https://github.com/duckdb/duckdb/archive/refs/tags/v$DUCKDB_VERSION.tar.gz"
  if command -v sha256sum >/dev/null; then
    SUM=$(sha256sum "$TAR" | cut -d' ' -f1)
  else
    SUM=$(shasum -a 256 "$TAR" | cut -d' ' -f1)
  fi
  if [ "$SUM" != "$DUCKDB_SHA256" ]; then
    echo "build.sh: the SHA-256 of $TAR is $SUM, not $DUCKDB_SHA256" >&2
    exit 1
  fi
  tar -xzf "$TAR" -C "$CACHE"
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
EMU="-D_WASI_EMULATED_MMAN -D_WASI_EMULATED_SIGNAL -D_WASI_EMULATED_PROCESS_CLOCKS -D_WASI_EMULATED_GETPID"
SHIMS="-I $SRC/include -include $SRC/include/xo_threads.h -include $SRC/include/xo_posix.h"
(set -x
cmake -G Ninja -S "$DUCKDB" -B "$BUILD/duckdb" \
  -DCMAKE_SYSTEM_NAME=Generic -DCMAKE_SYSTEM_PROCESSOR=wasm32 \
  -DCMAKE_C_COMPILER="$BIN/cc" -DCMAKE_CXX_COMPILER="$BIN/c++" \
  -DCMAKE_AR="$BIN/ar" -DCMAKE_RANLIB="$BIN/ranlib" \
  -DCMAKE_TRY_COMPILE_TARGET_TYPE=STATIC_LIBRARY -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_C_FLAGS="${EH[*]} $EMU" \
  -DCMAKE_CXX_FLAGS="$SHIMS ${EH[*]} $EMU" \
  -DOVERRIDE_GIT_DESCRIBE="v$DUCKDB_VERSION" \
  -DDISABLE_THREADS=1 -DDISABLE_EXTENSION_LOAD=1 -DENABLE_BUILTIN_HTTPLIB=OFF \
  -DBUILD_SHELL=0 -DBUILD_UNITTESTS=0 -DENABLE_SANITIZER=0 -DENABLE_UBSAN=0 \
  -DENABLE_JEMALLOC=0 -DEXPLICIT_EXCEPTIONS=1 \
  -DDUCKDB_CAPABILITIES=none \
  -DBUILD_EXTENSIONS="$EXTENSIONS" -DSTATICALLY_LINK_EXTENSIONS="$EXTENSIONS" \
  -DSKIP_EXTENSIONS="icu;autocomplete;tpch;tpcds;delta;demo_capi;loader" >/dev/null
)
TARGETS=(duckdb_static)
IFS=';' read -ra EXTS <<<"$EXTENSIONS"
for e in "${EXTS[@]}"; do
  TARGETS+=("${e}_extension")
done
ninja -C "$BUILD/duckdb" -j "$JOBS" "${TARGETS[@]}"

# Link the module.
OUT=$SRC/duckdb.wasm
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
LIBS=("$BUILD/duckdb/src/libduckdb_static.a")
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
zig c++ "${TARGET[@]}" "${EH[@]}" -nostdlib++ -mexec-model=reactor \
  -Wl,--no-entry -Wl,--export=malloc -Wl,--export=free \
  -o "$TMP/duckdb.wasm" "$TMP/xo.o" "$TMP/loader.o" "$TMP/xo_posix.o" \
  -Wl,--start-group "${LIBS[@]}" "$CXX/libxocxx.a" -Wl,--end-group \
  -lwasi-emulated-mman -lwasi-emulated-signal -lwasi-emulated-process-clocks -lwasi-emulated-getpid
wasm-opt -O2 --strip-debug --strip-producers \
  --enable-bulk-memory --enable-nontrapping-float-to-int --enable-sign-ext \
  --enable-mutable-globals --enable-exception-handling --enable-reference-types \
  --enable-multivalue \
  -o "$OUT" "$TMP/duckdb.wasm"
)

ls -l "$OUT"
