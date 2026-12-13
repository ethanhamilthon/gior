#!/bin/sh
# Install a verified, unpacked release or a local build.
set -eu
root=$(cd "$(dirname "$0")" && pwd)
if [ -f "$root/gior" ]; then binary=$root/gior
else binary=$root/../bin/gior; fi
bin=${BIN_DIR:-${PREFIX:-$HOME/.local}/bin}
umask 077
mkdir -p "$bin"
tmp=$(mktemp "$bin/.gior.XXXXXX")
trap 'rm -f "$tmp"' EXIT
install -m755 "$binary" "$tmp"
mv -f "$tmp" "$bin/gior"
printf 'Installed %s/gior\n' "$bin"
