"""Paths and tunable constants. Runtime settings (providers, models) live in the DB."""
from __future__ import annotations

import os
from pathlib import Path

GIOR_HOME = Path(os.environ.get("GIOR_HOME", "~/.gior")).expanduser()
DB_PATH = Path(os.environ.get("GIOR_DB", GIOR_HOME / "gior.db")).expanduser()
PLUGIN_PACKAGES = GIOR_HOME / "plugin-packages"

MAX_TOOL_OUTPUT = 10_000  # chars of tool output sent back to the model
PREVIEW_LINES = 3         # tool output lines shown in the TUI

PROTOS = ("chat", "responses")
EFFORTS = ("none", "minimal", "low", "medium", "high", "xhigh")
