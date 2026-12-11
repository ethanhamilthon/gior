"""Compact activity view: one line per step with tool activity + the turn spinner line.

    ✓ 2 reads, thought 2s                                 100ms · 6 KB
    • running: pytest tests · bash, thought 4s               4s · 3 KB
    ✻ 46s · 10 steps
"""
from __future__ import annotations

import os, time

from giortui.editor import cw, width as text_width
from giortui.render import ACCENT, GRAY, GRAY_DIM, Text

STAR = "·✢✳✶✻✽✻✶✳✢"  # turn spinner
PULSE = "·•●•"        # running call indicator
STAR_FPS, PULSE_FPS = 10, 5
LABELS = {"sh": "bash"}  # counter label per host function (default: its name)
VERBS = {"sh": "running:", "read": "Reading", "edit": "Editing", "write": "Writing",
         "append": "Appending", "grep": "Searching", "remove": "Removing", "view": "Viewing"}


def frame(frames: str, fps: float, now: float | None = None) -> str:
    return frames[int((time.monotonic() if now is None else now) * fps) % len(frames)]


def fmt_duration(s: float) -> str:
    if s < 1:
        return f"{round(s * 1000)}ms"
    if s < 60:
        return f"{s:.0f}s"
    m, s = divmod(int(s), 60)
    return f"{m}m {s}s" if m < 60 else f"{m // 60}h {m % 60}m"


def fmt_size(n: int) -> str:
    if n < 1024:
        return f"{n} B"
    if n < 1024 * 1024:
        return f"{n / 1024:.0f} KB"
    return f"{n / 1024 / 1024:.1f} MB"


def _display_path(path: str) -> str:
    cwd = os.getcwd()
    if os.path.isabs(path) and (path == cwd or path.startswith(cwd + os.sep)):
        return os.path.relpath(path, cwd)
    return path


def describe(name: str, arg: str) -> str:
    """Action of a host function call, e.g. `Reading src/app.py`."""
    arg = " ".join(str(arg).split())
    verb = VERBS.get(name)
    if verb is None:
        return f"running: {name}"
    if name == "grep":
        arg = f'"{arg}"'
    elif name != "sh":
        arg = _display_path(arg)
    return f"{verb} {arg}".rstrip()


def tail(text: str, w: int) -> str:
    """Last part of `text` fitting `w` cells; cut start is marked with …"""
    if text_width(text) <= w:
        return text
    used, i = 1, len(text)
    while i > 0 and used + cw(text[i - 1]) <= w:
        i -= 1
        used += cw(text[i])
    return "…" + text[i:].lstrip()


class CallLine:
    """One tool call. States: writing (args streaming) → running → ok | failed."""

    def __init__(self, tool: str, thought: float | None = None) -> None:
        self.tool, self.thought = tool, thought
        self.calls: dict[str, int] = {}
        self.line_changes: dict[str, tuple[int, int]] = {}
        self.action: str | None = None
        self.state = "writing"
        self.started: float | None = None
        self.ended: float | None = None
        self.size = 0
        self.exit: int | None = None

    @property
    def done(self) -> bool:
        return self.state in ("ok", "failed")

    def start(self) -> None:
        self.state, self.started = "running", time.monotonic()

    def output(self, out: str) -> None:
        self.size = len(out.encode("utf-8", "replace"))

    def event(self, name: str, arg: str) -> None:
        self.calls[name] = self.calls.get(name, 0) + 1
        self.action = describe(name, arg)

    def finish(self, failed: bool, calls: dict[str, int] | None = None, exit: int | None = None,
               *, elapsed: float | None = None, line_changes: dict | None = None) -> None:
        if calls:
            self.calls = dict(calls)
        if line_changes is not None:
            self.line_changes = line_changes
        self.state = "failed" if failed else "ok"
        self.exit = exit
        self.ended = time.monotonic()
        if elapsed is not None:
            self.started = self.ended - elapsed

    def snapshot(self) -> dict:
        assert self.done and self.ended is not None
        return dict(tool=self.tool, thought=self.thought, calls=self.calls,
                    line_changes=self.line_changes, failed=self.state == "failed",
                    elapsed=None if self.started is None else self.ended - self.started,
                    size=self.size, exit=self.exit)

    @classmethod
    def from_snapshot(cls, data: dict) -> CallLine:
        line = cls(data["tool"], data["thought"])
        line.calls = data["calls"]
        line.line_changes = data.get("line_changes", {})
        line.state = "failed" if data["failed"] else "ok"
        line.size, line.exit = data["size"], data["exit"]
        if (elapsed := data["elapsed"]) is not None:
            line.started, line.ended = 0.0, elapsed
        return line

    def render(self, width: int, now: float | None = None) -> str:
        now = time.monotonic() if now is None else now
        if self.state == "ok":
            icon = Text("✓", GRAY_DIM)
        elif self.state == "failed":
            icon = Text("✗", GRAY)
        else:
            icon = Text(frame(PULSE, PULSE_FPS, now), ACCENT)

        items = []
        for name, n in (self.calls or ({self.tool: 1} if self.done else {})).items():
            label = LABELS.get(name, name)
            if n == 1:
                item = label
            else:
                suffix = "es" if label.endswith(("s", "sh", "ch", "x", "z")) else "s"
                item = f"{n} {label}{suffix}"
            if name in self.line_changes:
                removed, added = self.line_changes[name]
                changes = "/".join(filter(None, (f"-{removed}" if removed else "", f"+{added}" if added else "")))
                if changes:
                    item += f" ({changes})"
            items.append(item)
        if self.thought is not None:
            items.append(f"thought {fmt_duration(self.thought)}")
        left = Text(style=GRAY)
        if not self.done:
            left.append(self.action or (f"running: {self.tool}" if self.state == "running" else "writing..."))
            if items:
                left.append(" · ", GRAY_DIM)
        left.append(", ".join(items), GRAY_DIM)

        right: list[tuple[str, str]] = []
        if self.done and self.exit is not None:
            right.append((f"exit {self.exit}", GRAY))
        if self.done or self.started is not None:
            end = self.ended if self.ended is not None else now
            right.append((fmt_duration(0 if self.started is None else max(0, end - self.started)), GRAY_DIM))
            right.append((fmt_size(self.size), GRAY_DIM))

        avail = width - 2  # minus the icon
        def rw() -> int:
            return sum(text_width(t) for t, _ in right) + 3 * max(len(right) - 1, 0)
        if width < 3:
            return icon.lines(max(width, 1))[0] if width else ""
        if len(right) == 3 and rw() + 3 > avail:
            right.pop(0)  # time and size take priority over the exit code
        while right and rw() + 3 > avail:
            right.pop()
        lw = min(text_width(left.plain), avail - (rw() + 2 if right else 0))
        row = icon.lines(1)[0] + " " + (left.lines(max(lw, 1), ellipsis=True)[0] if left.plain else "")
        if right:
            r = Text()
            for k, (t, style) in enumerate(right):
                if k:
                    r.append(" · ", GRAY_DIM)
                r.append(t, style)
            row += " " * max(avail - lw - rw(), 2) + r.lines(rw())[0]
        return row


def reasoning_line(width: int, reasoning: str, now: float | None = None) -> str:
    t = Text(frame(PULSE, PULSE_FPS, now) + " ", ACCENT)
    t.append(tail(" ".join(reasoning.split()), max(width - 2, 1)), f"{GRAY_DIM} italic")
    return t.lines(width, ellipsis=True)[0]


def spinner_line(width: int, elapsed: float, steps: int,
                 now: float | None = None, done: bool = False, *, steering: bool = False) -> str:
    """Turn line; `done` gives the static summary kept in the scrollback."""
    t = Text(("✻" if done else frame(STAR, STAR_FPS, now)) + " ", ACCENT)
    secs = int(elapsed)
    t.append(f"{secs}s" if secs < 60 else fmt_duration(secs), GRAY)
    t.append(f" · {steps} step{'s' if steps != 1 else ''}", GRAY_DIM)
    if steering:
        t.append(" · steering...", f"{GRAY_DIM} italic")
    return t.lines(width, ellipsis=True)[0]
