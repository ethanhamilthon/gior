#!/bin/sh
# Install tuse: curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/tuse/main/install.sh | sh
# TUSE_VERSION=v0.17.0 picks a release (default: latest), TUSE_INSTALL_DIR the target folder.
# On first install choose packages interactively, or set TUSE_PACKAGES (space-separated).
# TUSE_NO_CONFIG=1 leaves the config and packages alone.
set -eu

REPO="ethanhamilthon/tuse"
DIR="${TUSE_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${TUSE_VERSION:-latest}"
CONFIG="$HOME/.tuse/init.lua"

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "tuse: unsupported OS: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=x86_64 ;;
  arm64 | aarch64) arch=aarch64 ;;
  *) echo "tuse: unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

asset="tuse-$os-$arch.tar.gz"
if [ "$VERSION" = latest ]; then
  url="https://github.com/$REPO/releases/latest/download/$asset"
else
  url="https://github.com/$REPO/releases/download/$VERSION/$asset"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $url"
curl -fsSL "$url" -o "$tmp/$asset"
tar -xzf "$tmp/$asset" -C "$tmp"
mkdir -p "$DIR"
mv "$tmp/tuse" "$DIR/tuse"
chmod +x "$DIR/tuse"
echo "Installed $("$DIR/tuse" --version) to $DIR/tuse"

if [ -z "${TUSE_NO_CONFIG:-}" ] && [ ! -e "$CONFIG" ] && [ ! -L "$CONFIG" ] && [ -d "$tmp/packages" ]; then
  root=${CONFIG%/*}
  selected=""
  interactive=false
  if [ "${TUSE_PACKAGES+x}" != x ] && ( : </dev/tty >/dev/tty ) 2>/dev/null; then interactive=true; fi
  for name in login skills mcp status autorename; do
    case $name in
      login) desc="sign in with a CLIProxyAPI subscription" ;;
      skills) desc="discover SKILL.md files" ;;
      mcp) desc="connect to MCP servers" ;;
      status) desc="report session status to the terminal" ;;
      autorename) desc="title sessions using an LLM (requires sqlite3)" ;;
    esac
    if "$interactive"; then
      printf 'Install %s (%s)? [y/N] ' "$name" "$desc" >/dev/tty
      IFS= read -r answer </dev/tty || answer=n
      case $answer in y|Y|yes|Yes|YES) ;; *) continue ;; esac
    else
      case " ${TUSE_PACKAGES:-} " in *" $name "*) ;; *) continue ;; esac
    fi
    selected="$selected $name"
  done

  mkdir -p "$root"
  printf '%s\n' '-- Enable packages here, then /reload.' >"$tmp/init.lua"
  for name in $selected; do
    dest="$root/packages/$name"
    if [ -e "$dest" ] || [ -L "$dest" ]; then
      echo "Keeping existing $dest"
      echo "Not enabling an existing package automatically; add its setup call yourself."
      continue
    else
      mkdir -p "$root/packages"
      cp -R "$tmp/packages/$name" "$dest"
    fi
    printf 'require("packages/%s"){}\n' "$name" >>"$tmp/init.lua"
  done
  cp "$tmp/init.lua" "$CONFIG"
  echo "Wrote $CONFIG"
fi

case ":$PATH:" in
  *":$DIR:"*) ;;
  *) echo "Add $DIR to your PATH: export PATH=\"$DIR:\$PATH\"" ;;
esac
