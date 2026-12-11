"""Text input: a string + cursor, word-wrapped layout, and key handling."""
from __future__ import annotations

from wcwidth import wcwidth

from giortui.references import references


def cw(c: str) -> int:
    """Terminal cells taken by one character."""
    return max(wcwidth(c), 0)


def width(s: str) -> int:
    return sum(cw(c) for c in s)


def wrap(text: str, w: int) -> list[tuple[int, int]]:
    """Word-wrap into rows of at most `w` cells. Returns (start, end) indices per row; the
    '\n' between lines belongs to no row. A space at a soft break stays at the row end."""
    w = max(w, 1)
    rows: list[tuple[int, int]] = []
    pos = 0
    for line in text.split("\n"):
        start, stop = pos, pos + len(line)
        while True:
            i, used, space = start, 0, -1
            while i < stop and used + cw(text[i]) <= w:
                used += cw(text[i])
                if text[i] == " ":
                    space = i
                i += 1
            if i >= stop:
                rows.append((start, stop))
                break
            if text[i] == " ":  # the overflowing char is a space: break right after it
                cut = i + 1
            elif space >= start:  # break after the last space that fits
                cut = space + 1
            else:  # one long word: hard break
                cut = max(i, start + 1)
            rows.append((start, cut))
            start = cut
        pos = stop + 1
    return rows


def is_newline(key) -> bool:
    return (key.name in ("KEY_SHIFT_ENTER", "KEY_SHIFT_KP_ENTER", "KEY_ALT_ENTER", "KEY_CTRL_J")
            or str(key) in ("\n", "\x1b\r", "\x1b\n", "\x1b[27;2;13~"))


def is_enter(key) -> bool:
    # Blessed also names legacy Ctrl+J (LF) KEY_ENTER.
    return not is_newline(key) and (str(key) == "\r" or key.name in ("KEY_ENTER", "KEY_KP_ENTER"))


class Editor:
    def __init__(self, text: str = "", password: bool = False, *, file_refs: bool = False) -> None:
        self.file_refs = file_refs
        self.text, self.cur, self.password = text, len(text), password

    def set(self, text: str) -> None:
        self.text, self.cur = text, len(text)

    def shown(self) -> str:
        return "•" * len(self.text) if self.password else self.text

    def projection(self) -> tuple[str, list[int], list[tuple[int, int]]]:
        """Visible text, display-boundary to source mapping, and highlighted spans."""
        if not self.file_refs:
            return self.shown(), list(range(len(self.text) + 1)), []
        chunks, offsets, accents = [], [0], []
        pos = 0
        for a, b, label in references(self.text):
            chunks.extend((self.text[pos:a], label))
            offsets.extend(range(pos + 1, a + 1))
            start = len(offsets) - 1
            offsets.extend([a] * (len(label) - 1) + [b])
            accents.append((start, len(offsets) - 1))
            pos = b
        chunks.append(self.text[pos:])
        offsets.extend(range(pos + 1, len(self.text) + 1))
        return "".join(chunks), offsets, accents

    # ---- layout
    def layout(self, w: int) -> tuple[list[str], int, int]:
        """Rows of text wrapped to `w` cells, plus the cursor (row, col)."""
        rows, r, c, _ = self.styled_layout(w)
        return rows, r, c

    def styled_layout(self, w: int):
        s, offsets, accents = self.projection()
        rows = wrap(s, w)
        cursor = offsets.index(self.cur)
        r = self._row(rows, cursor)
        spans = [[(max(lo, a) - a, min(hi, b) - a) for lo, hi in accents if lo < b and hi > a]
                 for a, b in rows] if accents else []
        return [s[a:b] for a, b in rows], r, width(s[rows[r][0]:cursor]), spans

    @staticmethod
    def _row(rows: list[tuple[int, int]], cursor: int) -> int:
        return max(k for k, (a, _) in enumerate(rows) if a <= cursor)

    def move_row(self, delta: int, w: int) -> bool:
        s, offsets, _ = self.projection()
        rows = wrap(s, w)
        cursor = offsets.index(self.cur)
        r = self._row(rows, cursor)
        if not 0 <= r + delta < len(rows):
            return False
        col = width(s[rows[r][0]:cursor])
        a, b = rows[r + delta]
        if r + delta + 1 < len(rows) and rows[r + delta + 1][0] == b:
            b -= 1
        i, used = a, 0
        while i < b and used + cw(s[i]) <= col:
            used += cw(s[i])
            i += 1
        target = offsets[i]
        if target == self.cur and i != cursor and delta > 0:
            target = next((offset for offset in offsets[i:] if offset > self.cur), target)
        self.cur = target
        return True

    # ---- editing
    def insert(self, s: str) -> None:
        s = s.replace("\r\n", "\n").replace("\r", "\n").replace("\t", "    ")
        s = "".join(c for c in s if c == "\n" or c.isprintable())
        self.text = self.text[:self.cur] + s + self.text[self.cur:]
        self.cur += len(s)

    def _cut(self, a: int, b: int) -> None:
        if self.file_refs:
            for lo, hi, _ in references(self.text):
                if lo < b and a < hi:
                    a, b = min(a, lo), max(b, hi)
        self.text = self.text[:a] + self.text[b:]
        self.cur = a

    def handle(self, key, w: int) -> bool:
        """Apply an editing key. Returns False if the key is not an editing key."""
        previous = self.cur
        k, name, t = str(key), key.name or "", self.text
        bol = t.rfind("\n", 0, self.cur) + 1
        eol = t.find("\n", self.cur) % (len(t) + 1)
        if name == "BRACKETED_PASTE":
            self.insert(key.text)
        elif is_newline(key):
            self.insert("\n")  # Ctrl+J / Alt+Enter / Shift+Enter
        elif name in ("KEY_BACKSPACE", "KEY_CTRL_H") or k in ("\x7f", "\x08"):
            if self.cur:
                self._cut(self.cur - 1, self.cur)
        elif name in ("KEY_DELETE", "KEY_CTRL_D") or k == "\x04":
            self._cut(self.cur, self.cur + 1)
        elif name in ("KEY_LEFT", "KEY_CTRL_B") or k == "\x02":
            self.cur = max(0, self.cur - 1)
        elif name in ("KEY_RIGHT", "KEY_CTRL_F") or k == "\x06":
            self.cur = min(len(t), self.cur + 1)
        elif name in ("KEY_HOME", "KEY_CTRL_A") or k == "\x01":
            self.cur = bol
        elif name in ("KEY_END", "KEY_CTRL_E") or k == "\x05":
            self.cur = eol
        elif name == "KEY_CTRL_U" or k == "\x15":  # Ctrl+U: delete to line start
            self._cut(bol, self.cur)
        elif name == "KEY_CTRL_K" or k == "\x0b":  # Ctrl+K: delete to line end
            self._cut(self.cur, eol)
        elif name == "KEY_CTRL_W" or k == "\x17" or name == "KEY_ALT_BACKSPACE":  # Ctrl+W: delete word back
            i = self.cur
            while i > 0 and t[i - 1].isspace():
                i -= 1
            while i > 0 and not t[i - 1].isspace():
                i -= 1
            self._cut(i, self.cur)
        elif name in ("KEY_CTRL_LEFT", "KEY_ALT_LEFT", "KEY_ALT_B") or k == "\x1bb":
            i = self.cur
            while i > 0 and t[i - 1].isspace():
                i -= 1
            while i > 0 and not t[i - 1].isspace():
                i -= 1
            self.cur = i
        elif name in ("KEY_CTRL_RIGHT", "KEY_ALT_RIGHT", "KEY_ALT_F") or k == "\x1bf":
            i = self.cur
            while i < len(t) and t[i].isspace():
                i += 1
            while i < len(t) and not t[i].isspace():
                i += 1
            self.cur = i
        elif not key.is_sequence and k and k.isprintable():
            self.insert(k)
        else:
            return False
        if self.file_refs:
            for lo, hi, _ in references(self.text):
                if lo < self.cur < hi:
                    self.cur = hi if self.cur >= previous else lo
                    break
        return True
