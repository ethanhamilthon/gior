from giorlib.tools.base import Tool
from giorlib.tools.python import PythonTool


def default_tools() -> list[Tool]:
    return [PythonTool()]


__all__ = ["Tool", "PythonTool", "default_tools"]
