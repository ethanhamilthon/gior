"""Render Markdown tokens to terminal rows, including incomplete streamed blocks."""
from __future__ import annotations

from collections.abc import Iterable

from markdown_it import MarkdownIt
from markdown_it.tree import SyntaxTreeNode
from wcwidth import width as display_width

from giortui.editor import cw, width as text_width
from giortui.render import ACCENT, RESET, Text, code_lines, sgr

_PARSER = MarkdownIt("commonmark", {"html": False}).enable(["table", "strikethrough"])
_INLINE = {"strong": "bold", "em": "italic", "s": "strike", "link": f"underline {ACCENT}"}


def inline(node: SyntaxTreeNode, text: Text, style: str = "") -> None:
    kind = node.type
    if kind in ("text", "html_inline"):
        text.append(node.content, style)
    elif kind == "code_inline":
        text.append(node.content, f"{style} {ACCENT}")
    elif kind in ("softbreak", "hardbreak"):
        text.append(" " if kind == "softbreak" else "\n", style)
    elif kind == "image":
        text.append(node.content, style + " dim")
    else:
        start = len(text.plain)
        for child in node.children:
            inline(child, text, style + " " + _INLINE.get(kind, ""))
        if kind == "link" and (url := node.attrs.get("href")) and url != text.plain[start:]:
            text.append(f" ({url})", style + " dim")


def _column_widths(minimums: list[int], preferred: list[int], budget: int) -> list[int]:
    if sum(preferred) <= budget:
        return preferred
    # Cap the widest columns first, leaving short columns at their natural width.
    lo, hi = 1, min(budget, max(preferred))
    while lo < hi:
        cap = (lo + hi + 1) // 2
        if sum(max(m, min(p, cap)) for m, p in zip(minimums, preferred)) <= budget:
            lo = cap
        else:
            hi = cap - 1
    widths = [max(m, min(p, lo)) for m, p in zip(minimums, preferred)]
    remaining = budget - sum(widths)
    for i, natural in enumerate(preferred):
        if not remaining:
            break
        if widths[i] < natural:
            widths[i] += 1
            remaining -= 1
    return widths


def _table(node: SyntaxTreeNode, width: int, style: str) -> list[str]:
    rows: list[list[Text]] = []
    for group in node.children:
        for row in group.children:
            cells = []
            for cell in row.children:
                text = Text(style=style + (" bold" if group.type == "thead" else ""))
                inline(cell, text)
                cells.append(text)
            rows.append(cells)

    header = node.children[0].children[0]
    alignments = [cell.attrs.get("style", "") for cell in header.children]
    dim = sgr(style + " dim")
    minimums, preferred = [], []
    for column in zip(*rows):
        minimum = max((cw(ch) for cell in column for ch in cell.plain), default=1)
        minimums.append(max(1, minimum))
        preferred.append(max(minimums[-1], max(text_width(cell.plain) for cell in column)))

    gaps = len(preferred) - 1
    separator = " │ " if sum(minimums) + 3 * gaps <= width else "│"
    budget = width - len(separator) * gaps
    out = []
    if sum(minimums) > budget:
        # If even compact columns cannot fit, stack the cells instead of losing them.
        for i, row in enumerate(rows):
            if i:
                out.append(dim + "─" * width + RESET)
            for cell in row:
                out.extend(line if display_width(line) <= width else "…"
                           for line in cell.lines(width))
        return out

    widths = _column_widths(minimums, preferred, budget)
    rule = ("─┼─" if separator == " │ " else "┼").join("─" * w for w in widths)
    for i, row in enumerate(rows):
        if i == 1:
            out.append(dim + rule + RESET)
        columns = [cell.lines(w) for cell, w in zip(row, widths)]
        for j in range(max(map(len, columns))):
            parts = []
            for lines, w, align in zip(columns, widths, alignments):
                line = lines[j] if j < len(lines) else ""
                padding = w - display_width(line)
                if align == "text-align:right":
                    left = padding
                elif align == "text-align:center":
                    left = padding // 2
                else:
                    left = 0
                parts.append(" " * left + line + " " * (padding - left))
            out.append((dim + separator + RESET).join(parts))
    if len(rows) == 1:
        out.append(dim + rule + RESET)
    return out


def _blocks(nodes: Iterable[SyntaxTreeNode], width: int, style: str, *, gap: bool = True) -> list[str]:
    rows: list[str] = []
    for node in nodes:
        block = _block(node, width, style)
        if block:
            if rows and gap:
                rows.append("")
            rows.extend(block)
    return rows


def _block(node: SyntaxTreeNode, width: int, style: str) -> list[str]:
    kind = node.type
    if kind in ("fence", "code_block"):
        return ["  " + row for row in code_lines(node.content, max(2, width - 2))]
    if kind == "hr":
        return Text("─" * width, style + " dim").lines(width)
    if kind in ("paragraph", "heading"):
        text = Text(style=style + (f" bold {ACCENT}" if kind == "heading" else ""))
        inline(node, text)
        return text.lines(width)
    if kind == "blockquote":
        return ["│ " + row for row in _blocks(node.children, max(2, width - 2), style + " italic")]
    if kind in ("bullet_list", "ordered_list"):
        rows = []
        start = int(node.attrs.get("start", 1))
        for i, item in enumerate(node.children, start):
            marker = "• " if kind == "bullet_list" else f"{i}. "
            indent = min(len(marker), max(0, width - 2))
            inner = _blocks(item.children, width - indent, style, gap=False) or [""]
            rows += [marker[:indent] + inner[0], *(" " * indent + line for line in inner[1:])]
        return rows
    if kind == "table":
        return _table(node, width, style)
    return _blocks(node.children, width, style)


def markdown_lines(source: str, width: int, style: str = "") -> list[str]:
    tree = SyntaxTreeNode(_PARSER.parse(source))
    return _blocks(tree.children, width, style)
