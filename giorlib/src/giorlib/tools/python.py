"""`python` tool backed by a persistent REPL subprocess."""
from __future__ import annotations

from typing import Callable

from giorlib.repl import Repl
from giorlib.tools.base import OnEvent, Tool, ToolResult
from giorlib.utils.jsonstream import final_field, partial_field


class PythonTool(Tool):
    name = "python"
    description = "Execute Python code in a persistent REPL and return the output."
    parameters = {
        "type": "object",
        "properties": {"code": {"type": "string", "description": "Python code to run"}},
        "required": ["code"],
    }

    def __init__(self, cwd: str | None = None, *, functions=None) -> None:
        self.repl = Repl(cwd, functions=functions)

    async def start(self) -> None:
        await self.repl.start()

    async def close(self) -> None:
        await self.repl.stop()

    async def reset(self) -> None:
        await self.repl.restart()

    def interrupt(self) -> None:
        self.repl.interrupt()

    def preview(self, args: str, final: bool = False) -> str:
        return final_field(args, "code") if final else partial_field(args, "code")

    async def run(self, args: str, on_output: Callable[[str], None],
                  on_event: OnEvent | None = None) -> ToolResult:
        r = await self.repl.run(final_field(args, "code"), on_output, on_event)
        exit = r.exit if r.exit else None
        return ToolResult(r.output, r.images, r.calls, r.error or exit is not None, exit,
                          edit_files=r.edit_files if r.calls else None, line_changes=r.line_changes)
