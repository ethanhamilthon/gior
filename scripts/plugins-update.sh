#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd -P)
plugins=${GIOR_HOME:-$HOME/.gior}/plugins
[ -d "$plugins" ] && [ ! -L "$plugins" ] || exit 0
plugins=$(cd "$plugins" && pwd -P)
[ "$plugins" != "$root/plugins" ] || exit 1

for src in "$root"/plugins/*; do
    name=${src##*/}
    dest=$plugins/$name
    [ -d "$src" ] && [ ! -L "$src" ] || continue
    [ -d "$dest" ] && [ ! -L "$dest" ] || continue
    stage=$(mktemp -d "$plugins/.update.XXXXXX")
    trap 'rm -rf "$stage"' EXIT
    cp -R "$src" "$stage/new"
    trap - EXIT
    mv "$dest" "$stage/old"
    if ! mv "$stage/new" "$dest"; then
        mv "$stage/old" "$dest"
        exit 1
    fi
    rm -rf "$stage"
    printf 'Updated %s\n' "$name"
done
