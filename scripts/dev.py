"""Start the workspace CLI with defaults for bundled plugins only."""
from pathlib import Path
import tomllib

from giortui.cli import main
from giorlib.plugins import GROUP


def bundled_plugins(workspace: Path) -> tuple[str, ...]:
    names: set[str] = set()
    for manifest in (workspace / "gior-plugins").glob("*/pyproject.toml"):
        with manifest.open("rb") as file:
            project = tomllib.load(file).get("project", {})
        names.update(project.get("entry-points", {}).get(GROUP, {}))
    return tuple(sorted(names))


if __name__ == "__main__":
    main(default_plugins=bundled_plugins(Path(__file__).resolve().parents[1]))
