"""Small ANSI renderer. Styles are generated here; input never supplies escape codes."""
from __future__ import annotations

import re
from dataclasses import dataclass, field
from typing import Callable

from giortui.editor import cw, wrap

_C0 = re.compile(r"[\x00-\x08\x0b-\x1f\x7f-\x9f]")
_SGR = {"bold": "1", "dim": "2", "italic": "3", "underline": "4", "strike": "9",
        "red": "31"}
# palette: one accent for the whole app + two grays
ACCENT = "#b8a9e8"      # soft lavender
GRAY = "#8a8a8a"        # secondary text
GRAY_DIM = "#5c5c5c"    # separators, least important details
BOX = "\x1b[38;2;255;255;255;48;2;48;48;48m"
BOX_FAINT = "\x1b[38;2;120;120;120m"
RESET = "\x1b[0m"


def clean(text: str) -> str:
    return _C0.sub("", text.replace("\r\n", "\n")).expandtabs(4)


def sgr(style: str) -> str:
    codes = []
    for word in style.split():
        if word in _SGR:
            codes.append(_SGR[word])
        elif word.startswith("#"):
            codes.append("38;2;" + ";".join(str(int(word[i:i + 2], 16)) for i in (1, 3, 5)))
    return f"\x1b[{';'.join(codes)}m" if codes else ""


def crop_end(text: str, width: int) -> int:
    for i, c in enumerate(text):
        width -= cw(c)
        if width < 0:
            return i
    return len(text)


@dataclass
class Text:
    plain: str = ""
    style: str = ""
    spans: list[tuple[int, int, str]] = field(default_factory=list, init=False)

    def __post_init__(self) -> None:
        self.plain = clean(self.plain)

    def append(self, text: str, style: str = "") -> None:
        text = clean(text)
        start = len(self.plain)
        self.plain += text
        if style and text:
            self.spans.append((start, len(self.plain), style))

    @classmethod
    def assemble(cls, *parts: str | tuple[str, str]) -> Text:
        text = cls()
        for part in parts:
            text.append(part) if isinstance(part, str) else text.append(*part)
        return text

    def _segment(self, start: int, end: int, style: str = "") -> str:
        value = self.plain[start:end]
        prefix = sgr(f"{self.style} {style}")
        return prefix + value + RESET if prefix and value else value

    def lines(self, width: int, *, ellipsis: bool = False) -> list[str]:
        if ellipsis:
            stop = self.plain.find("\n")
            stop = len(self.plain) if stop < 0 else stop
            shortened = stop < len(self.plain) or crop_end(self.plain[:stop], width) < stop
            rows = [(0, crop_end(self.plain[:stop], width - shortened))]
        else:
            rows = wrap(self.plain, width)
            shortened = False
        out = []
        i = 0
        for a, b in rows:
            b = a + len(self.plain[a:b].rstrip(" "))
            while i < len(self.spans) and self.spans[i][1] <= a:
                i += 1
            row, pos = [], a
            for k in range(i, len(self.spans)):
                lo, hi, style = self.spans[k]
                if lo >= b:
                    break
                row.extend((self._segment(pos, min(lo, b)), self._segment(max(lo, a), min(hi, b), style)))
                pos = min(hi, b)
            row.append(self._segment(pos, b))
            out.append("".join(row) + ("…" if shortened else ""))
        return out


Renderable = Text | Callable[[int], list[str]]


def code_lines(code: str, width: int) -> list[str]:
    return Text(clean(code).rstrip("\n")).lines(width)
