#!/bin/sh
# Cross-compile with an unpacked upstream Lua 5.4 source tree and Zig.
set -eu
: "${LUA_SRC:?Set LUA_SRC to the absolute path to Lua 5.4 src/}"
case "$LUA_SRC" in /*) ;; *) echo "LUA_SRC must be absolute" >&2;exit 1;; esac
arch=${1:-amd64}
case "$arch" in amd64) cpu=x86_64;; arm64) cpu=aarch64;; *) exit 2;; esac
out="$PWD/bin/linux-$arch"
mkdir -p "$out"
export GOOS=linux GOARCH="$arch" CGO_ENABLED=1
export CC="zig cc -target $cpu-linux-musl"
(
 cd "$out"
 objects=''
 for f in "$LUA_SRC"/*.c; do
  case "$f" in */lua.c|*/luac.c|*/onelua.c) continue;; esac
  obj=${f##*/}; obj=${obj%.c}.o
  $CC -O2 -DLUA_USE_LINUX -c "$f" -o "$obj"
  objects="$objects $obj"
 done
 zig ar rcs liblua.a $objects
)
CGO_CFLAGS="-I$LUA_SRC" CGO_LDFLAGS="$out/liblua.a -lm -ldl" go build -tags staticlua -trimpath -ldflags '-s -w -linkmode external -extldflags -static' -o "$out/gior" ./giorclient
