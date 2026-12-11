"""System prompts."""
from __future__ import annotations

import os

from giorlib.repl.host import SIGNATURES

SYSTEM_TEMPLATE = """`python` executes code in a persistent Python REPL. Variables and imports persist between calls until the REPL resets. stdout and stderr are returned. The REPL displays the repr of the final expression when it has a displayable value, and displayable helper results can also appear from earlier top-level expressions.

Working directory: {cwd}

Built-in helpers available in the REPL:
{host}"""


def system_prompt(cwd: str | None = None) -> str:
    return SYSTEM_TEMPLATE.format(cwd=os.getcwd() if cwd is None else cwd, host=SIGNATURES)
