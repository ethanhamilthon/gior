#!/usr/bin/env bash
# Install standalone wheels on the user's PATH and refresh bundled plugins.
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v uv >/dev/null 2>&1; then
  echo "uv not found. Install it: brew install uv" >&2
  exit 1
fi

case "${1:-}" in
  ""|--copy) ;;
  --uninstall) exec uv tool uninstall gior ;;
  *) echo "usage: $0 [--uninstall]" >&2; exit 2 ;;
esac

unset PYTHONPATH PYTHONHOME
wheel_dir=$(mktemp -d "${TMPDIR:-/tmp}/gior-install.XXXXXXXX")
trap 'rm -rf -- "$wheel_dir"' EXIT
uv build --all-packages --wheel --out-dir "$wheel_dir"

shopt -s nullglob
lib=("$wheel_dir"/giorlib-*.whl)
tui=("$wheel_dir"/gior-*.whl)
if [[ ${#lib[@]} -ne 1 || ${#tui[@]} -ne 1 ]]; then
  echo "Expected one wheel each for giorlib and gior" >&2
  exit 1
fi
uv tool install --force --reinstall "${tui[0]}" --with "${lib[0]}"

plugins=()
for wheel in "$wheel_dir"/*.whl; do
  case "$wheel" in
    "${lib[0]}"|"${tui[0]}") ;;
    *) plugins+=("$wheel") ;;
  esac
done
bin_dir=$(uv tool dir --bin)
if [[ ${#plugins[@]} -gt 0 ]]; then
  "$bin_dir/gior" install "${plugins[@]}"
fi
case ":$PATH:" in
  *":$bin_dir:"*) printf 'Ready: gior\n' ;;
  *) printf 'Installed: %s/gior. Run uv tool update-shell to add it to PATH.\n' "$bin_dir" ;;
esac
