from __future__ import annotations


def clip(s: str, limit: int) -> str:
    """Keep head and tail of long text."""
    if len(s) <= limit:
        return s
    h = limit // 2
    return (f"{s[:h]}\n... [{len(s) - limit} chars truncated — print less; read files in parts with "
            f"read(path, start, limit), find lines with grep()] ...\n{s[-h:]}")
