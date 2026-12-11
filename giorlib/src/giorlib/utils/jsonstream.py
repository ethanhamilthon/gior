"""Helpers for streamed (possibly incomplete) JSON tool arguments."""
from __future__ import annotations

import json, re

_ESC = {"n": "\n", "t": "\t", "r": "\r", "b": "\b", "f": "\f"}


def partial_field(args: str, key: str) -> str:
    """Extract the (possibly incomplete) string value of `key` from streamed JSON."""
    m = re.search(r'"' + re.escape(key) + r'"\s*:\s*"', args)
    if not m:
        return ""
    s, out, i = args[m.end():], [], 0
    while i < len(s):
        c = s[i]
        if c == '"':
            break
        if c == "\\":
            if i + 1 >= len(s):
                break
            e = s[i + 1]
            if e == "u":
                if i + 6 > len(s):
                    break
                try:
                    out.append(chr(int(s[i + 2 : i + 6], 16)))
                except ValueError:
                    pass
                i += 6
                continue
            out.append(_ESC.get(e, e))
            i += 2
            continue
        out.append(c)
        i += 1
    return "".join(out)


def final_field(args: str, key: str) -> str:
    try:
        return json.loads(args)[key]
    except Exception:
        return partial_field(args, key)
