#!/usr/bin/env bash
# Run workspace code with state isolated from the installed CLI.
set -euo pipefail
cd "$(dirname "$0")/.."
unset PYTHONPATH PYTHONHOME
export GIOR_HOME="$PWD/.gior"
export GIOR_DB="$GIOR_HOME/gior.db"
export UV_PROJECT_ENVIRONMENT="$GIOR_HOME/venv"
# Keep metrics opt-in, but never inherit a path outside the dev home.
if [[ -n "${GIOR_METRICS:-}" ]]; then
  export GIOR_METRICS="$GIOR_HOME/metrics.jsonl"
fi
mkdir -p -m 700 "$GIOR_HOME"
exec uv run --all-packages -- python scripts/dev.py "$@"
