"""Directory navigation using the shared Pick prompt."""
import asyncio
import os
from pathlib import Path
from typing import TYPE_CHECKING

from giortui.editor import is_enter
from giortui.prompts import Item, Menu, Pick
from giortui.references import encode

if TYPE_CHECKING:
    from giortui.app import AgentApp


def entries(directory: Path, root: Path, shortcuts: list[tuple[str, str]]):
    items, refs, dirs = [], {}, {}
    if directory != root:
        items.append(Item("", "../", pinned=True))
        dirs[""] = directory.parent
    with os.scandir(directory) as scan:
        for entry in sorted(scan, key=lambda e: (e.name.casefold(), e.name)):
            path = Path(entry.path)
            value = str(path.relative_to(root))
            is_dir = entry.is_dir()
            items.append(Item(value, entry.name + ("/" if is_dir else ""), str(path.parent)))
            refs[value] = entry.name, str(path)
            if is_dir:
                dirs[value] = path
    if directory == root:
        seen = {path for _, path in refs.values()}
        for label, raw in shortcuts:
            try:
                path = Path(os.path.normpath(raw))
                if not path.is_absolute() or str(path) in seen or not path.is_file():
                    continue
            except (OSError, ValueError):
                continue
            seen.add(str(path))
            value = str(path)
            items.append(Item(value, label, str(path.parent)))
            refs[value] = label, value
    return items, refs, dirs


class FilePick(Pick):
    def __init__(self, app: "AgentApp", root: Path):
        super().__init__(f"Choose a file · {root}", [])
        self.app = app
        self.root = self.directory = root
        self.refs, self.dirs = {}, {}
        self.shortcuts = []
        self.loading: asyncio.Task | None = None

    def navigate(self, target: Path, *, initial: bool = False):
        self.loading = self.app.spawn(self.load(target, initial=initial))

    async def load(self, target: Path, *, initial: bool):
        try:
            if initial:
                self.shortcuts = await self.app.g.filepick()
            items, refs, dirs = await asyncio.to_thread(entries, target, self.root, self.shortcuts)
        except OSError as exc:
            self.error = str(exc)
        else:
            self.error = ""
            self.directory = target
            self.title = f"Choose a file · {target}"
            self.ed.set("")
            self.menu = Menu(items)
            self.refs, self.dirs = refs, dirs
        finally:
            self.loading = None
            self.app.invalidate()

    def cancel(self, *, keep_trigger: bool = False):
        if self.loading is not None:
            self.loading.cancel()
        self.done("@" if keep_trigger else None)

    def key(self, key, w):
        if key.name == "KEY_ESCAPE":
            self.cancel(keep_trigger=True)
        elif self.loading is not None:
            return
        elif key.name == "KEY_TAB" or str(key) == "\t" or is_enter(key):
            if (item := self.menu.selected()) is not None:
                if item.value in self.dirs and (not is_enter(key) or not item.value):
                    self.navigate(self.dirs[item.value])
                elif is_enter(key):
                    self.done(encode(*self.refs[item.value]))
        else:
            super().key(key, w)
