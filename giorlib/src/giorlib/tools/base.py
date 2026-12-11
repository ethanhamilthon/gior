"""Tool interface. Add a new tool = subclass Tool and register it in tools/__init__.py."""
from __future__ import annotations

from typing import Callable


OnEvent = Callable[[str, str], None]  # (sub-operation name, its argument), e.g. ("read", "a.py")


class ToolResult(str):
    """Tool output text. Extra attrs for the model/UI:
    `.images` = [{"name", "mime", "data" (base64)}] to show the model;
    `.calls` = {operation: count} (e.g. host functions used by python code);
    `.edit_files` = unique paths targeted by edit() calls, when known;
    `.failed` = the call ended with an error; `.exit` = exit code to show (None = none)."""

    images: list[dict]
    calls: dict[str, int]
    failed: bool
    exit: int | None
    edit_files: set[str] | None

    def __new__(cls, text: str, images: list[dict] | None = None, calls: dict[str, int] | None = None,
                failed: bool = False, exit: int | None = None, *,
                edit_files: set[str] | None = None,
                line_changes: dict[str, tuple[int, int]] | None = None) -> "ToolResult":
        r = super().__new__(cls, text)
        r.images, r.calls, r.failed, r.exit = images or [], calls or {}, failed, exit
        r.edit_files = edit_files
        r.line_changes = line_changes or {}
        return r

    def with_text(self, text: str) -> "ToolResult":
        return ToolResult(text, self.images, self.calls, self.failed, self.exit, edit_files=self.edit_files,
                          line_changes=self.line_changes)


class Tool:
    name: str = ""
    description: str = ""
    parameters: dict = {"type": "object", "properties": {}}

    @property
    def schema(self) -> dict:
        return {"name": self.name, "description": self.description, "parameters": self.parameters}

    async def start(self) -> None: ...
    async def close(self) -> None: ...
    async def reset(self) -> None: ...
    def interrupt(self) -> None: ...

    def preview(self, args: str, final: bool = False) -> str:
        """Human-readable view of streamed JSON args (`final` = args are complete)."""
        return args

    async def run(self, args: str, on_output: Callable[[str], None],
                  on_event: OnEvent | None = None) -> str | ToolResult:
        raise NotImplementedError
