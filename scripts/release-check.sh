#!/usr/bin/env bash
# Build and test the exact artifacts that may later be published.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
out=${1:-dist/release}
shift || true
mkdir -p "$out"
out=$(cd "$out" && pwd)
if [[ -n $(ls -A "$out") ]]; then
  echo "Use an empty artifact directory: $out" >&2
  exit 1
fi
uv build --all-packages --no-sources --out-dir "$out"
# uv build may create an output-local .gitignore; it is not a release artifact.
rm -f -- "$out/.gitignore"
uv run --no-project python scripts/check_release.py --artifacts "$out" "$@"
work=$(mktemp -d "${TMPDIR:-/tmp}/gior-release.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
unset PYTHONPATH PYTHONHOME
cd "$work"
uv venv --python 3.11 lib
uv pip install --python lib/bin/python "$out"/giorlib-*.whl
lib/bin/python -I "$root/scripts/check_release.py" --smoke lib
uv venv --python 3.11 all
uv pip install --python all/bin/python "$out"/*.whl
all/bin/python -I "$root/scripts/check_release.py" --smoke all
uv venv --python 3.11 source
uv pip install --python source/bin/python --find-links "$out" "$out"/*.tar.gz
source/bin/python -I "$root/scripts/check_release.py" --smoke all
