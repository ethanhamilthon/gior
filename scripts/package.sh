#!/bin/sh
set -eu
binary=${1:?provide binary}
name=gior-${2:?provide version}-${3:?provide OS}-${4:?provide architecture}
mkdir -p dist
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir "$stage/$name"
cp "$binary" "$stage/$name/gior"
cp README.md LICENSE VERSION scripts/install.sh giorlib/init.lua "$stage/$name/"
cp -R plugins docs "$stage/$name/"
COPYFILE_DISABLE=1 tar -C "$stage" -czf "dist/$name.tar.gz" "$name"
(cd dist; shasum -a 256 "$name.tar.gz" > "$name.tar.gz.sha256")
