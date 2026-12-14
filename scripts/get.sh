#!/bin/sh
# Download, verify and install the latest Gior release:
#   curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/gior/main/scripts/get.sh | sh
# Environment: GIOR_VERSION (e.g. 0.0.1, default latest), PREFIX or BIN_DIR (default ~/.local/bin),
# GIOR_HOME (default ~/.gior; official plugins are copied only if <home>/plugins does not exist).
set -eu
repo=ethanhamilthon/gior
fail() { printf 'gior: %s\n' "$*" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || fail 'curl is required'
command -v tar >/dev/null 2>&1 || fail 'tar is required'

case $(uname -s) in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail "unsupported OS: $(uname -s)" ;;
esac
case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) fail "unsupported architecture: $(uname -m)" ;;
esac
# Rosetta reports x86_64; prefer the native binary.
if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
    arch=arm64
fi

version=${GIOR_VERSION:-}
if [ -z "$version" ]; then
    url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest") ||
        fail 'cannot resolve the latest release'
    version=${url##*/}
fi
version=${version#v}
case $version in '' | *[!0-9A-Za-z.-]*) fail "invalid version: $version" ;; esac

name=gior-$version-$os-$arch
base=https://github.com/$repo/releases/download/v$version
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf 'Downloading %s\n' "$name"
curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz" || fail "no release archive for $os-$arch in v$version"
curl -fsSL -o "$tmp/$name.tar.gz.sha256" "$base/$name.tar.gz.sha256" || fail 'checksum download failed'
if command -v sha256sum >/dev/null 2>&1; then check='sha256sum -c'
elif command -v shasum >/dev/null 2>&1; then check='shasum -a 256 -c'
else fail 'sha256sum or shasum is required'; fi
(cd "$tmp" && $check "$name.tar.gz.sha256" >/dev/null) || fail 'checksum mismatch'
tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
sh "$tmp/$name/install.sh"

home=${GIOR_HOME:-$HOME/.gior}
if [ ! -e "$home/plugins" ] && [ ! -L "$home/plugins" ]; then
    mkdir -p "$home"
    cp -R "$tmp/$name/plugins" "$home/plugins"
    printf 'Installed official plugins into %s/plugins\n' "$home"
fi

bin=${BIN_DIR:-${PREFIX:-$HOME/.local}/bin}
case ":$PATH:" in
    *":$bin:"*) ;;
    *) printf 'Add %s to your PATH, e.g. export PATH="%s:$PATH"\n' "$bin" "$bin" ;;
esac
printf 'Run gior to start.\n'
