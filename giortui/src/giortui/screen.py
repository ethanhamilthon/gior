"""Inline terminal output: finished lines go to the normal scrollback; a small "live" region
at the bottom (streaming block, status, input) is erased and redrawn on every frame."""
from __future__ import annotations

import sys
from collections.abc import Sequence
from contextlib import contextmanager

from blessed import Terminal

from giortui.editor import Editor, width, wrap
from giortui.render import ACCENT, BOX, BOX_FAINT, RESET, Renderable, clean, crop_end, sgr

try:  # skip blessed's XTGETTCAP probe: up to 5 s startup delay on terminals that don't reply
    from blessed._capabilities import TermcapResponse
    _NO_PROBE = {"_xtgettcap_data": TermcapResponse(supported=False)}
except ImportError:
    _NO_PROBE = {}

USER_BOX_PADDING = 1
SYNC_ON, SYNC_OFF = "\x1b[?2026h", "\x1b[?2026l"  # synchronized output: no flicker


class Screen:
    def __init__(self) -> None:
        try:
            self.term = Terminal(**_NO_PROBE)
        except TypeError:
            self.term = Terminal()
        self.cursor_row = 0  # cursor row inside the live region (0 = its first row)
        self.shown: list[str] = []  # live rows as currently on screen (for diffing)
        self.shown_size = (0, 0)  # terminal size the live rows were drawn at
        self.cursor_visible = True

    @contextmanager
    def input_mode(self):
        t = self.term
        paste = t.DecPrivateMode.BRACKETED_PASTE
        with t.raw(), t.cursor_shape("steady_bar"):
            # Kitty disambiguation + alternate keys for Shift+Enter and layout-aware shortcuts.
            # Unsupported terminals ignore it; pop restores the previous flags.
            if t.does_styling:
                t.stream.write("\x1b[>5u")
                t.stream.flush()
            try:
                t._dec_mode_set_enabled(paste)  # don't wait for a terminal query
                yield
            finally:
                t._dec_mode_set_disabled(paste)
                if t.does_styling:
                    t.stream.write("\x1b[<u")
                t.stream.write("\x1b[?25h")
                t.stream.flush()

    @property
    def width(self) -> int:
        return max(self.term.width - 1, 10)  # never touch the last column: no auto-wrap surprises

    @property
    def user_box_width(self) -> int:
        return self.width - 2 * USER_BOX_PADDING

    def render_user_message(self, text: str) -> list[str]:
        rows, _, _, accents = Editor(clean(text), file_refs=True).styled_layout(self.user_box_width)
        return self.render_user_box("\n".join(rows), wrapped=True, accents=accents)

    def render_user_box(self, text: str, *, wrapped: bool = False, faint: bool = False,
                        accents: Sequence[Sequence[tuple[int, int]]] = ()) -> list[str]:
        text = clean(text)
        w = self.user_box_width
        if wrapped:
            rows = text.split("\n")
        else:
            rows = [text[a:b] for a, b in wrap(text, w)]
        padding = " " * self.width
        padded = [padding]
        for i, row in enumerate(rows):
            row = row[:crop_end(row, w)]
            pos = 0
            colored = []
            for a, b in accents[i] if i < len(accents) else ():
                if a >= len(row):
                    break
                colored.extend((row[pos:a], sgr(ACCENT), row[a:b], BOX))
                pos = b
            padded.append(" " + "".join(colored) + row[pos:] + " " * (w - width(row) + 1))
        padded.append(padding)
        style = BOX + BOX_FAINT if faint else BOX  # faint = placeholder text
        return [style + row + RESET for row in padded]

    def render(self, value: Renderable) -> list[str]:
        return value(self.width) if callable(value) else value.lines(self.width)

    def draw(self, committed: list[str], live: list[str], cursor: tuple[int, int] | None) -> None:
        """Print `committed` into scrollback and show `live` below it. `cursor` = (row, col)
        inside `live`, or None to hide it. Without `committed` only changed rows are rewritten."""
        top = max(0, len(live) - (self.term.height - 1))  # keep the bottom if too tall
        live = live[top:]
        size = (self.term.width, self.term.height)
        out = [SYNC_ON]
        if committed or not live or not self.shown or self.shown_size != size:
            self._full(out, committed, live)
        else:
            self._diff(out, live)
        self.shown, self.shown_size = live, size
        if cursor is not None and live:
            self._goto(out, max(cursor[0] - top, 0))
            col = cursor[1]
            out.append("\r" + (f"\x1b[{col}C" if col else ""))
        # touch visibility only when it changes: toggling it resets the blink and can delay the caret
        visible = cursor is not None and bool(live)
        if visible != self.cursor_visible:
            out.append("\x1b[?25h" if visible else "\x1b[?25l")
            self.cursor_visible = visible
        out.append(SYNC_OFF)
        sys.stdout.write("".join(out))
        sys.stdout.flush()

    def _goto(self, out: list[str], row: int) -> None:
        """Move the cursor vertically to `row` of the live region (rows must already exist)."""
        if row < self.cursor_row:
            out.append(f"\x1b[{self.cursor_row - row}A")
        elif row > self.cursor_row:
            out.append(f"\x1b[{row - self.cursor_row}B")
        self.cursor_row = row

    def _full(self, out: list[str], committed: list[str], live: list[str]) -> None:
        out.append("\r")
        self._goto(out, 0)
        out.append("\x1b[J")
        out += [l + "\r\n" for l in committed]
        out.append("\r\n".join(live))
        self.cursor_row = max(len(live) - 1, 0)

    def _diff(self, out: list[str], live: list[str]) -> None:
        old = self.shown
        for j, line in enumerate(live):
            if j < len(old):
                if old[j] != line:
                    self._goto(out, j)
                    out.append("\r" + line + RESET + "\x1b[K")
            else:  # rows below the old region don't exist yet: create them with newlines (may scroll)
                self._goto(out, j - 1)
                out.append("\r\n" + line)
                self.cursor_row = j
        if len(live) < len(self.shown):  # region shrank: clear the leftover rows
            self._goto(out, len(live))
            out.append("\r\x1b[J")
