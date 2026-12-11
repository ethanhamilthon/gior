"""Update plugin enablement without discarding existing TOML settings."""
from collections.abc import MutableMapping
from pathlib import Path

import tomlkit
from tomlkit.items import InlineTable


def enable_plugins(path: Path, names: set[str]) -> None:
    if not names:
        return
    try:
        document = tomlkit.parse(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        document = tomlkit.document()
    plugins = document.setdefault("plugins", tomlkit.table())
    if not isinstance(plugins, MutableMapping):
        raise ValueError("plugins must be a TOML table")
    changed = False
    for name in sorted(names):
        if name not in plugins:
            plugins[name] = (tomlkit.inline_table() if isinstance(plugins, InlineTable)
                             else tomlkit.table())
        settings = plugins[name]
        if not isinstance(settings, MutableMapping):
            raise ValueError(f"plugins.{name} must be a TOML table")
        if "enabled" not in settings:
            settings["enabled"] = True
            changed = True
    if changed:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(tomlkit.dumps(document), encoding="utf-8")
