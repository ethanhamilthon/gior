from __future__ import annotations

import os
from dataclasses import dataclass, field
from typing import Literal


@dataclass
class Provider:
    name: str
    base: str | None = None
    key: str | None = None        # literal key or "$ENV_VAR"
    proto: str = "chat"           # "chat" | "responses"
    headers: dict = field(default_factory=dict)

    def resolved_key(self) -> str | None:
        if self.key and self.key.startswith("$"):
            name = self.key[1:]
            if not (value := os.environ.get(name)):
                raise ValueError(f"Configure environment variable ${name} for provider {self.name!r}")
            return value
        return self.key

    def masked_key(self) -> str:
        if not self.key:
            return "—"
        if self.key.startswith("$"):
            return self.key
        return self.key[:4] + "…" + self.key[-4:] if len(self.key) > 12 else "****"


@dataclass
class Session:
    id: str
    title: str | None = None
    provider: str | None = None
    model: str | None = None
    effort: str | None = None
    created_at: str = ""
    updated_at: str = ""
    cwd: str | None = None


StepType = Literal["user", "steer", "output", "image", "legacy"]
StepStatus = Literal["running", "completed", "stopped", "failed", "interrupted"]
MessageType = Literal["user", "agent", "image", "call", "output", "reasoning"]


@dataclass(frozen=True, slots=True)
class Message:
    id: str
    seq: int
    type: MessageType
    payload: dict
    created_at: str


@dataclass(frozen=True, slots=True)
class StepUsage:
    input_tokens: int | None = None
    output_tokens: int | None = None
    cached_tokens: int | None = None
    request_bytes: int | None = None
    first_output_ms: float | None = None
    stream_ms: float | None = None
    outcome: str = "error"


@dataclass(frozen=True, slots=True)
class Activity:
    seq: int
    type: str
    after_message: int
    payload: dict


@dataclass(frozen=True, slots=True)
class Step:
    id: str
    seq: int
    type: StepType
    status: StepStatus
    turn_id: str | None
    usage: StepUsage | None
    started_at: str
    finished_at: str | None
    messages: tuple[Message, ...]
    activities: tuple[Activity, ...]

    @property
    def agent_messages(self) -> tuple[Message, ...]:
        return tuple(m for m in self.messages if m.type == "agent")

    @property
    def calls(self) -> tuple[Message, ...]:
        return tuple(m for m in self.messages if m.type == "call")

    @property
    def outputs(self) -> tuple[Message, ...]:
        return tuple(m for m in self.messages if m.type == "output")

    @property
    def reasoning(self) -> tuple[Message, ...]:
        return tuple(m for m in self.messages if m.type == "reasoning")
