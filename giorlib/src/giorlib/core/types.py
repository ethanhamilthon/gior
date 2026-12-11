"""Shared types. History is provider-neutral so a session can switch provider/model.

Message formats (plain JSON-serializable dicts):
  {"role": "user", "content": str}
  {"role": "assistant", "content": str | None,
   "tool_calls": [{"id", "name", "arguments"}],     # optional
   "raw": {"responses": [...output items...]}}       # optional, backend-specific replay data
  {"role": "tool", "call_id": str, "content": str,
   "images": [{"name", "mime", "data" (base64)}]}    # optional; sent as a user message after tool results

Tool image bytes live in memory; the DB stores absolute paths and optional compression modes.
"""
from __future__ import annotations

from dataclasses import dataclass


@dataclass
class ToolCall:
    id: str
    name: str
    arguments: str  # raw JSON string

    def to_dict(self) -> dict:
        return {"id": self.id, "name": self.name, "arguments": self.arguments}
