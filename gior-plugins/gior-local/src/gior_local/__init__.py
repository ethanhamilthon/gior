"""Add project instructions to the system prompt."""
import asyncio
import os

from giorlib.plugins.api import PromptContext, system_prompt
from giorlib.utils.files import regular_file_opener

RULES_FILE = "AGENTS.md"
RULES_TEMPLATE = """

# Project rules ({name})
The following is the content of the {name} file in the working directory: rules for this
project written by its maintainers. Follow them; they take precedence over defaults above.

<{name}>
{rules}
</{name}>"""

def project_rules(cwd: str) -> str:
    """AGENTS.md from the working directory, read fresh so edits apply to the next request."""
    try:
        with open(os.path.join(cwd, RULES_FILE), encoding="utf-8", opener=regular_file_opener) as f:
            rules = f.read().strip()
    except (OSError, UnicodeDecodeError):
        return ""
    return RULES_TEMPLATE.format(name=RULES_FILE, rules=rules) if rules else ""


@system_prompt
async def describe(config, ctx: PromptContext) -> str | None:
    return await asyncio.to_thread(project_rules, ctx.cwd)
