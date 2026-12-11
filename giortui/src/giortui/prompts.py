"""Inline prompts drawn in the live region. Both share one layout: content above, the input box
at the bottom (where the chat input lives), so the input never moves.

  Ask   — text above the input (title, help, error); the input is the answer. The chat input
          itself is an Ask without a title.
  Pick  — a titled list above the input; the input is the filter.

Await `prompt.result`; it resolves to the answer, or None on Esc / Ctrl+C."""
from __future__ import annotations

import asyncio
from dataclasses import dataclass
from typing import TYPE_CHECKING, Callable

from giortui.editor import Editor, is_enter, is_newline, width
from giortui.render import ACCENT, GRAY, GRAY_DIM, Text
from giortui.screen import USER_BOX_PADDING

if TYPE_CHECKING:
    from giortui.screen import Screen

HINT = "#5a5a5a"  # key hints in headers


@dataclass
class Item:
    value: str
    label: str
    hint: str = ""
    pinned: bool = False  # always shown, ignores the filter (e.g. "+ Add provider")


def header(scr: Screen, title: str, hint: str = "") -> list[str]:
    """`title` on the left, a dim key hint flush right (dropped when it doesn't fit)."""
    w = scr.width - 1
    t = Text(" " + title, style="bold")
    gap = w - width(t.plain) - width(hint)
    if hint and gap >= 2:
        t.append(" " * gap + hint, HINT)
    return t.lines(scr.width, ellipsis=True)


def input_box(scr: Screen, ed: Editor, placeholder: str = "") -> tuple[list[str], int, int]:
    """Render the padded input box and return its rows and cursor position."""
    rows, r, c, accents = ed.styled_layout(scr.user_box_width)
    text = placeholder if not ed.text else "\n".join(rows)
    # wrap() can keep an overflowing space at a soft break.
    cursor_col = min(c, scr.user_box_width) + USER_BOX_PADDING
    box = scr.render_user_box(text, wrapped=True, faint=not ed.text, accents=accents)
    return box, r + USER_BOX_PADDING, cursor_col


class Prompt:
    def __init__(self) -> None:
        self._result: asyncio.Future | None = None

    @property
    def result(self) -> asyncio.Future:
        if self._result is None:  # lazy: the chat input is created before the loop runs
            self._result = asyncio.get_running_loop().create_future()
        return self._result

    def done(self, value) -> None:
        if not self.result.done():
            self.result.set_result(value)

    def cancel(self) -> None:
        self.done(None)

    def key(self, key, w: int) -> None: ...

    def above(self, scr: Screen) -> list[str]:
        """Rows drawn above the input box."""
        return []

    def render(self, scr: Screen) -> tuple[list[str], tuple[int, int]]:
        lines = self.above(scr)
        rows, r, c = input_box(scr, self.ed, self.placeholder)
        return lines + rows, (len(lines) + r, c)


# ---------------------------------------------------------------- Ask
class Ask(Prompt):
    """Text above the input. Enter = accept (after `validate`), Esc = cancel."""

    def __init__(self, label: str = "", help: str = "", default: str = "", placeholder: str = "",
                 password: bool = False, validate: Callable[[str], str | None] | None = None,
                 multiline: bool = False) -> None:
        super().__init__()
        self.label, self.help, self.placeholder, self.validate = label, help, placeholder, validate
        self.multiline = multiline
        self.ed = Editor(default, password)
        self.error = ""

    def key(self, key, w: int) -> None:
        self.error = ""
        if key.name == "KEY_ESCAPE":
            self.cancel()
        elif is_enter(key):
            v = self.ed.text.strip()
            if self.validate and (err := self.validate(v)):
                self.error = err
            else:
                self.done(v)
        elif self.multiline or not is_newline(key):
            self.ed.handle(key, w)

    def above(self, scr: Screen) -> list[str]:
        if not self.label:
            return []
        lines = header(scr, self.label, "enter · esc")
        if self.error:
            lines += scr.render(Text(" " + self.error, style="red"))
        elif self.help:
            lines += scr.render(Text(" " + self.help, style="dim"))
        return lines + [""]


# ---------------------------------------------------------------- Menu / Pick
class Menu:
    """A filterable list with a selection. Rendering only; the owner feeds it the query."""

    VISIBLE = 6

    def __init__(self, items: list[Item], current: str | None = None,
                 allow_custom: bool = False, custom_label: str = "Use “{}”") -> None:
        self.items, self.current = items, current
        self.allow_custom, self.custom_label = allow_custom, custom_label
        self.query: str | None = None
        self.sel = 0
        self.filter("")

    def options(self) -> list[Item]:
        q = (self.query or "").strip()
        ql = q.lower()
        hits = [i for i in self.items if i.pinned or ql in i.label.lower() or ql in i.value.lower()]
        # prefix matches first, original order otherwise
        hits.sort(key=lambda i: not (i.pinned or i.label.lower().startswith(ql)
                                     or i.value.lower().startswith(ql)))
        if self.allow_custom and q and not any(i.value == q for i in self.items):
            hits.append(Item(q, self.custom_label.format(q)))
        return hits

    def filter(self, query: str) -> None:
        if query == self.query:
            return
        self.query = query
        opts = self.options()
        values = [o.value for o in opts]
        if not query.strip() and self.current in values:
            self.sel = values.index(self.current)
        else:  # first non-pinned match
            self.sel = next((k for k, o in enumerate(opts) if not o.pinned), 0)

    def move(self, delta: int) -> None:
        n = len(self.options())
        if n:
            self.sel = (self.sel + delta) % n if abs(delta) == 1 else max(0, min(n - 1, self.sel + delta))

    def selected(self) -> Item | None:
        opts = self.options()
        return opts[self.sel] if opts else None

    def lines(self, scr: Screen, title: str) -> list[str]:
        opts = self.options()
        n, vis = len(opts), self.VISIBLE
        top = max(0, min(self.sel - vis // 2, n - vis))
        count = f" {self.sel + 1 if n else 0}/{n} ─"
        rule = "─" * max(0, scr.width - width(count)) + count
        lines = Text(rule, GRAY_DIM).lines(scr.width, ellipsis=True)
        lines += Text(" " + title, "#ffffff").lines(scr.width, ellipsis=True)
        shown = opts[top:top + vis]
        col = min(max((width(o.label) for o in shown), default=0), scr.width // 2)
        for k, o in enumerate(shown, start=top):
            on = k == self.sel
            line = Text.assemble((" > " if on else "   ", ACCENT))
            line.append(o.label, ACCENT if on else GRAY)
            line.append(" ●" if o.value == self.current else "  ", ACCENT)
            if o.hint:
                line.append(" " * max(col - width(o.label), 0) + "  " + o.hint, GRAY_DIM)
            lines += line.lines(scr.width, ellipsis=True)
        if not opts:
            lines += scr.render(Text("   no matches", style="dim italic"))
        return lines + [""]


class Pick(Prompt):
    """Title and list above the input; the input filters. ↑/↓ move, Enter choose, Esc cancel.
    Resolves to Item.value."""

    def __init__(self, title: str, items: list[Item], current: str | None = None,
                 allow_custom: bool = False, custom_label: str = "Use “{}”",
                 placeholder: str = "filter…", error: str = "") -> None:
        super().__init__()
        self.title, self.placeholder, self.error = title, placeholder, error
        self.menu = Menu(items, current, allow_custom, custom_label)
        self.ed = Editor()

    def key(self, key, w: int) -> None:
        name = key.name or ""
        moves = {"KEY_UP": -1, "KEY_DOWN": 1, "KEY_PGUP": -Menu.VISIBLE, "KEY_PGDOWN": Menu.VISIBLE}
        if name == "KEY_ESCAPE":
            self.cancel()
        elif name in moves:
            self.menu.move(moves[name])
        elif is_enter(key):
            if item := self.menu.selected():
                self.done(item.value)
        elif not is_newline(key) and self.ed.handle(key, w):
            self.menu.filter(self.ed.text)

    def above(self, scr: Screen) -> list[str]:
        lines = self.menu.lines(scr, self.title)
        if self.error:
            lines[-1:-1] = Text(" " + self.error, "red").lines(scr.width, ellipsis=True)
        return lines
