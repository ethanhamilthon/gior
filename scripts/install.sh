#!/bin/sh
# Install a verified, unpacked release or a local build.
set -eu
root=$(cd "$(dirname "$0")" && pwd)
if [ -f "$root/gior" ]; then binary=$root/gior; startup=$root/init.lua
else root=$(dirname "$root"); binary=$root/bin/gior; startup=$root/giorlib/init.lua; fi
bin=${BIN_DIR:-${PREFIX:-$HOME/.local}/bin}
home=${GIOR_HOME:-$HOME/.gior}
umask 077
mkdir -p "$bin" "$home/plugins"
tmp=$(mktemp "$bin/.gior.XXXXXX")
trap 'rm -f "$tmp"' EXIT
install -m755 "$binary" "$tmp"
mv -f "$tmp" "$bin/gior"
# Replace only the exact pre-module default, never a customized startup file.
if [ ! -e "$home/init.lua" ] || cmp -s "$home/init.lua" - <<'OLD'
-- Edit this file to customize plugin loading.
for _, name in ipairs(gior.plugins) do gior.load(name) end
OLD
then
 cp "$startup" "$home/init.lua"
fi
for plugin in "$root"/plugins/*; do
 target="$home/plugins/${plugin##*/}"
 mkdir -p "$target"
 cp "$plugin/init.lua" "$target/init.lua"
done
printf 'Installed %s/gior\n' "$bin"
