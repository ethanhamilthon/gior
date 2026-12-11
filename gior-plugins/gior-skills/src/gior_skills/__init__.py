"""List available skills in the system prompt and file picker."""
import asyncio
import json
from pathlib import Path

import yaml

from giorlib.plugins.api import PromptContext, filepick, system_prompt
from giorlib.utils.files import regular_file_opener

def discover_skills(root: Path):
    """Yield metadata for valid skills without loading their full instructions."""
    for path in sorted(root.absolute().glob("*/SKILL.md")):
        try:
            with open(path, encoding="utf-8", opener=regular_file_opener) as f:
                lines = f.read(64 * 1024).splitlines()
            if not lines or lines[0] != "---" or "---" not in lines[1:]:
                continue
            meta = yaml.safe_load("\n".join(lines[1:lines.index("---", 1)]))
        except (OSError, ValueError, OverflowError, RecursionError, yaml.YAMLError):
            continue
        if not isinstance(meta, dict):
            continue
        name, description = meta.get("name"), meta.get("description")
        if not all(isinstance(s, str) and s.strip() for s in (name, description)):
            continue
        yield {"name": name, "description": description, "path": str(path)}


def available_skills(root: Path) -> str:
    skills = [json.dumps(skill, ensure_ascii=False) for skill in discover_skills(root)]
    if not skills:
        return ""
    return ("\n\n# Available skills\n"
            "When a skill matches the user's task, use read(path) to load its SKILL.md instructions.\n"
            + "\n".join(skills))


@system_prompt
async def describe(config, ctx: PromptContext) -> str | None:
    return await asyncio.to_thread(available_skills, Path.home() / ".agents" / "skills")

@filepick
def files(config) -> dict[str, str]:
    return {f"skill:{skill['name']}": skill["path"]
            for skill in discover_skills(Path.home() / ".agents" / "skills")}
