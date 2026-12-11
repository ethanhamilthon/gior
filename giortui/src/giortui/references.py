"""Wire representation and display projection for file references."""
import re

_ESCAPES = {"\\": "\\", "}": "}", "]": "]", "\n": "n", "\r": "r", "\t": "t"}
_UNESCAPE = {v: k for k, v in _ESCAPES.items()}
_ESCAPE = r"\\[\\}\]nrt]"
_PATTERN = re.compile(r"@@@file\{((?:" + _ESCAPE + r"|[^\\}\]\r\n\t])+)\}\[((?:"
                      + _ESCAPE + r"|[^\\}\]\r\n\t])+)\]")


def encode(label: str, path: str) -> str:
    def escape(text):
        return "".join("\\" + _ESCAPES[c] if c in _ESCAPES else c for c in text)

    return f"@@@file{{{escape(label)}}}[{escape(path)}]"


def references(text: str):
    """Yield source spans and single-line labels for well-formed references."""
    for match in _PATTERN.finditer(text):
        label, path = (re.sub(_ESCAPE, lambda m: _UNESCAPE[m[0][1]], part) for part in match.groups())
        if not path.startswith("/") or "\0" in path:
            continue
        yield match.start(), match.end(), "@" + "".join(c if c.isprintable() else "�" for c in label)
