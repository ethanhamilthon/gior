#!/bin/sh
# Offline installer smoke test; never touch the user's home or the network.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp/home" ARCHIVE="$tmp/release.tgz" PATH="$tmp/bin:$PATH"
unset TUSE_INSTALL_DIR TUSE_NO_CONFIG
mkdir -p "$tmp/bin"
printf '#!/bin/sh\necho test-release\n' > "$tmp/tuse"
tar czf "$ARCHIVE" packages -C "$tmp" tuse
printf '#!/bin/sh\ncp "$ARCHIVE" "$4"\n' > "$tmp/bin/curl"
chmod +x "$tmp/bin/curl"
export TUSE_PACKAGES='login mcp'
sh install.sh
root="$HOME/.tuse"
diff -r packages/login "$root/packages/login"
diff -r packages/mcp "$root/packages/mcp"
test ! -e "$root/packages/status"
test "$(grep '^require' "$root/init.lua")" = 'require("packages/login"){}
require("packages/mcp"){}'
printf '%s\n' '-- local edits' > "$root/init.lua"
TUSE_PACKAGES=status sh install.sh
test "$(cat "$root/init.lua")" = '-- local edits'
test ! -e "$root/packages/status"
