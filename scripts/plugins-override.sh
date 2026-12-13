#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd -P)
home=${GIOR_HOME:-$HOME/.gior}
mkdir -p "$home"
home=$(cd "$home" && pwd -P)
[ "$home" != "$root" ] && [ "$home" != / ] || exit 1
stage=$(mktemp -d "$home/.plugins.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cp -R "$root/plugins" "$stage/new"
if [ -e "$home/plugins" ] || [ -L "$home/plugins" ]; then
    mv "$home/plugins" "$stage/old"
fi
if ! mv "$stage/new" "$home/plugins"; then
    trap - EXIT
    echo "Replacement failed; check $stage for backup" >&2
    exit 1
fi
