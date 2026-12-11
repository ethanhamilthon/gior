"""Public decorators and callback types for Gior plugins."""
from __future__ import annotations
from collections.abc import Awaitable, Callable
from dataclasses import dataclass, field
from typing import TYPE_CHECKING, Literal

from giorlib.metrics import SessionUsage
from giorlib.store.models import Session

if TYPE_CHECKING:
    from giorlib.runtime import UserMessage

RuntimeKind = Literal[
    "turn.started", "user.message", "step.started", "agent.message", "step.finished",
    "call.started", "call.fn", "call.finished", "step.committed", "usage.updated",
    "status.changed", "note", "turn.finished",
]
LifecycleKind = Literal[
    "app.started", "session.activated", "session.deactivated", "session.renamed", "app.quit",
]
EventKind = RuntimeKind | LifecycleKind


class SessionInactive(RuntimeError):
    """The activation that produced this plugin handle is no longer current."""


@dataclass(frozen=True, slots=True)
class PluginSessionState:
    info: Session
    usage: SessionUsage
    busy: bool
    stopping: bool


@dataclass(frozen=True, slots=True)
class PluginSession:
    session_id: str
    _state: Callable[[], PluginSessionState] = field(repr=False)
    _prompt: Callable[[str | UserMessage], Awaitable[str]] = field(repr=False)

    def state(self) -> PluginSessionState:
        return self._state()

    async def prompt(self, message: str | UserMessage) -> str:
        return await self._prompt(message)


@dataclass(frozen=True, slots=True)
class Event:
    kind: EventKind
    data: dict
    session_id: str | None = None
    turn_id: str | None = None
    step_id: str | None = None
    seq: int | None = None
    session: PluginSession | None = None


Handler = Callable[[Event], Awaitable[None]]


@dataclass(frozen=True, slots=True)
class PromptContext:
    cwd: str
    session_id: str
    session_state: PluginSessionState | None = None


SystemPrompt = Callable[[PromptContext], Awaitable[str | None]]
FilePick = Callable[[], dict[str, str]]


def _mark(kind, name, fn):
    fn.__gior_hooks__ = (*getattr(fn, "__gior_hooks__", ()), (kind, name))
    return fn


def on(kind: EventKind):
    """Mark an async callback accepting (config, event)."""
    return lambda fn: _mark("event", kind, fn)


def system_prompt(fn):
    """Mark an async callback accepting (config, ctx)."""
    return _mark("prompt", None, fn)


def filepick(fn):
    """Mark a synchronous file picker accepting (config)."""
    return _mark("filepick", None, fn)


def repl_function(name: str):
    """Mark an async REPL callback accepting (config, /, ...)."""
    return lambda fn: _mark("repl", name, fn)
