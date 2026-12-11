"""Application-facing session and prompt API. No terminal dependencies."""
from __future__ import annotations

import asyncio
from collections import deque
from copy import deepcopy
from dataclasses import dataclass
from pathlib import Path
from time import monotonic
from typing import Callable
from uuid import uuid4

from giorlib.activity import summarize
from giorlib.config import DB_PATH
from giorlib.core import Agent, ToolCall
from giorlib.core.agent import Input, _restore_images
from giorlib.llm import list_models
from giorlib.metrics import SessionUsage
from giorlib.plugins import RUNTIME_KINDS, load_plugins
from giorlib.plugins.api import PluginSession, PluginSessionState, PromptContext, SessionInactive
from giorlib.store import Provider, Session, Store
from giorlib.store.history import flatten
from giorlib.store.models import Step
from giorlib.tools.base import Tool, ToolResult
from giorlib.tools.python import PythonTool
from giorlib.utils.processes import CleanupIncomplete


class PromptNotAccepted(RuntimeError):
    """A pending prompt could not be added to the current turn."""


@dataclass(frozen=True, slots=True)
class UserMessage:
    text: str


@dataclass(frozen=True, slots=True)
class Event:
    kind: str
    seq: int
    session_id: str
    turn_id: str
    data: dict
    step_id: str | None = None


@dataclass(frozen=True, slots=True)
class SessionSnapshot:
    info: Session
    steps: tuple[Step, ...]
    usage: SessionUsage

    @property
    def transcript(self) -> list[dict]:
        return flatten(((m.id, m.type, m.payload, None) for step in self.steps for m in step.messages), public=True)

    @property
    def activity(self) -> list[tuple[int, dict]]:
        return [(a.after_message, dict(kind=a.type, **a.payload)) for step in self.steps for a in step.activities]

    @property
    def id(self) -> str:
        return self.info.id


class Sessions:
    def __init__(self, store: Store, cwd: str, live_step: Callable[[], str | None]) -> None:
        self._store, self._cwd, self._live_step = store, cwd, live_step

    async def new(self, cwd: str | Path | None = None, *, inherit: str | None = None) -> str:
        settings = self._require(inherit) if inherit is not None else Session("")
        directory = Path(cwd if cwd is not None else self._cwd).resolve(strict=True)
        if not directory.is_dir():
            raise NotADirectoryError(directory)
        return self._store.create_session(settings.provider, settings.model, settings.effort,
                                          cwd=str(directory)).id

    def _require(self, sid: str) -> Session:
        if (s := self._store.get_session(sid)) is None:
            raise KeyError(f"No session #{sid}")
        return s

    async def get(self, sid: str) -> SessionSnapshot:
        return SessionSnapshot(self._require(sid), self._store.steps(sid, live_step_id=self._live_step()),
                               self._store.load_usage(sid))

    async def list(self, cwd: str | Path | None = None, *, limit: int | None = 20,
                   resumable_from: str | None = None) -> list[Session]:
        return self._store.list_sessions(limit=limit, cwd=cwd, resumable_from=resumable_from)


class Providers:
    def __init__(self, store: Store) -> None:
        self._store = store

    def list(self) -> list[Provider]:
        return self._store.list_providers()

    def get(self, name: str) -> Provider | None:
        return self._store.get_provider(name)

    def save(self, provider: Provider) -> None:
        self._store.save_provider(provider)

    def delete(self, name: str) -> bool:
        return self._store.delete_provider(name)

    models = staticmethod(list_models)


@dataclass(slots=True, eq=False)
class _Pending:
    text: str
    owner: asyncio.Task
    receipt: asyncio.Future[str]

    def input(self) -> Input | None:
        if not self.receipt.done() and not self.owner.cancelling():
            return Input(self.text, self.receipt.set_result)
        return None


class ActiveSession:
    def __init__(self, owner: Giorlib, session: Session) -> None:
        self._owner = owner
        self._events: asyncio.Queue[Event | None] = asyncio.Queue()
        self._closed = False
        self._closing: asyncio.Task | None = None
        self._task: asyncio.Task[None] | None = None
        self._pending: deque[_Pending] = deque()
        self._receipts: set[_Pending] = set()
        self._turn_id = ""
        self._seq = 0
        self._stop = False
        self._call: ToolCall | None = None
        self._step_activity: list[dict] = []
        plugins = owner._plugins
        python = PythonTool(session.cwd, functions=plugins.repl_functions if plugins is not None else None)
        self._agent = Agent(owner._store, [python], self, plugins=plugins, session=session)
        self._plugin_session = PluginSession(session.id, self._plugin_state, self._plugin_prompt)
        self._agent.prompt_context = self._plugin_prompt_context

    def _require_current(self) -> None:
        if self._closed or not self._owner._entered or self._owner.active is not self:
            raise SessionInactive(f"Session activation for {self._plugin_session.session_id!r} is no longer active")

    def _plugin_state(self) -> PluginSessionState:
        self._require_current()
        return PluginSessionState(self.info, self.usage, self.busy, self.stopping)

    def _plugin_prompt_context(self) -> PromptContext:
        info = self.info
        state = PluginSessionState(info, self.usage, self.busy, self.stopping)
        return PromptContext(info.cwd or self._owner.cwd, info.id, state)

    async def _plugin_prompt(self, message: str | UserMessage) -> str:
        self._require_current()
        if self._owner._lifecycle.locked() or self.busy:
            raise PromptNotAccepted("The session is busy or changing activation")
        # _prompt reserves the turn before its first await; there is no handoff
        # to a different activation or to the steering queue.
        return await self._prompt(_prompt_text(message))

    @property
    def info(self) -> Session:
        return deepcopy(self._agent.session)

    @property
    def usage(self) -> SessionUsage:
        return deepcopy(self._agent.usage)

    @property
    def provider(self) -> Provider | None:
        return self._agent.provider

    @property
    def busy(self) -> bool:
        return self._task is not None and not self._task.done()

    @property
    def stopping(self) -> bool:
        return self.busy and self._stop

    def check_ready(self) -> str | None:
        return self._agent.check_ready()

    def _idle(self) -> None:
        if self._closed or self.busy:
            raise RuntimeError("Session is closed or a turn is running")

    async def set_provider(self, name: str | None) -> None:
        self._idle()
        await self._agent.set_provider(name)

    def set_model(self, model: str | None) -> None:
        self._idle()
        self._agent.set_model(model)

    def set_effort(self, effort: str | None) -> None:
        self._idle()
        self._agent.set_effort(effort)

    def rename(self, title: str) -> None:
        self._idle()
        self._agent.rename_session(title)

    async def event(self) -> Event | None:
        if self._closed and self._events.empty():
            return None
        return await self._events.get()

    def _emit(self, kind: str, **data) -> None:
        self._seq += 1
        event = Event(kind, self._seq, self._agent.session.id, self._turn_id, data, self._agent.step_id)
        self._events.put_nowait(event)
        if kind in RUNTIME_KINDS and (bus := self._owner._plugins) is not None:
            bus.publish(kind, data, session_id=event.session_id, turn_id=event.turn_id,
                        step_id=event.step_id, seq=event.seq, session=self._plugin_session)

    def on_rename(self, title: str) -> None:
        self._owner._publish("session.renamed", self, title=title)

    def stop(self) -> None:
        if self.busy and not self._stop:
            self._stop = True
            self._agent.stop()

    async def close(self) -> None:
        if self._closing is not None:
            await asyncio.shield(self._closing)
        else:
            await self._owner._deactivate(self)

    async def _close(self, reason: str) -> None:
        if self._closing is None:
            self._closed = True
            self._closing = asyncio.create_task(self._retire(reason))
        await asyncio.shield(self._closing)

    async def _retire(self, reason: str) -> None:
        self.stop()
        try:
            if self.busy:
                assert self._task is not None
                waiters = {self._task}
                skip = self._owner._skip_grace
                second = asyncio.create_task(skip.wait()) if skip is not None else None
                if second is not None:
                    waiters.add(second)
                try:
                    await asyncio.wait(waiters, timeout=0.5, return_when=asyncio.FIRST_COMPLETED)
                    if not self._task.done():
                        self._task.cancel()
                finally:
                    if second is not None:
                        second.cancel()
        finally:
            try:
                await self._agent.close(close_plugins=False)
            finally:
                self._owner._publish("session.deactivated", self, reason=reason)
                self._events.put_nowait(None)
        if self._task is not None and not self._task.done():
            done, _ = await asyncio.wait((self._task,), timeout=0.25)
            if not done:
                raise CleanupIncomplete("Turn did not retire after cancellation")

    async def _prompt(self, text: str) -> str:
        if self._closed or self.stopping:
            raise PromptNotAccepted("The active session is closing or the turn is stopping")
        if err := self.check_ready():
            raise PromptNotAccepted(err)
        owner = asyncio.current_task()
        assert owner is not None
        pending = _Pending(text, owner, asyncio.get_running_loop().create_future())
        self._receipts.add(pending)
        if self.busy:
            self._pending.append(pending)
        else:
            self._stop = False
            self._task = asyncio.create_task(self._run(pending))
        try:
            return await asyncio.shield(pending.receipt)
        except asyncio.CancelledError:
            # Cancellation is only effective before the input is durably accepted.
            if pending.receipt.done() and not pending.receipt.cancelled():
                return pending.receipt.result()
            pending.receipt.cancel()
            raise
        finally:
            self._receipts.discard(pending)

    async def _run(self, initial: _Pending) -> None:
        self._agent.step_id = None
        self._turn_id = uuid4().hex
        self._started, self._steps = monotonic(), 0
        self._gap = True
        self._emit("turn.started", cwd=self._agent.session.cwd, model=self._agent.session.model)
        status, error = "failed", None
        try:
            first = initial.input()
            if self._stop or first is None:
                status = "stopped"
            else:
                status, error = await self._agent.run([first], turn_id=self._turn_id)
        except asyncio.CancelledError:
            status = "stopped"
        except Exception as exc:
            error = f"{type(exc).__name__}: {exc}"
        finally:
            self._pending.clear()
            for pending in self._receipts:
                if not pending.receipt.done():
                    pending.receipt.set_exception(PromptNotAccepted(error or "The turn ended before the prompt was accepted"))
            summary = dict(elapsed=monotonic() - self._started, steps=self._steps, gap=self._gap)
            try:
                self._record("summary", turn_id=self._turn_id, status=status, **summary)
            except Exception:
                status, error = "failed", "Could not save the turn summary"
            finally:
                self._emit("turn.finished", status=status, error=error, **summary)

    def _record(self, kind: str, **data) -> None:
        agent = self._agent
        if agent.step_id is not None:
            agent.store.add_activity(agent.step_id, len(agent.history), dict(kind=kind, **data))

    def take_steering(self) -> list[Input] | None:
        inputs = [item for pending in self._pending if (item := pending.input()) is not None]
        self._pending.clear()
        return inputs or None

    def on_status(self, status: str) -> None:
        self._emit("status.changed", text=status)

    async def on_step_start(self, message_id: str) -> None:
        self._step_activity.clear()
        self._steps += 1
        self._message_id = message_id
        self._thought_start = self._thought_end = None
        self._emit("step.started")

    def on_user(self, text: str, steering: bool, message_id: str) -> None:
        self._gap = True
        self._emit("user.message", text=text, steering=steering, message_id=message_id)

    async def on_reasoning(self, delta: str) -> None:
        if delta:
            self._thought_end = monotonic()
            if self._thought_start is None:
                self._thought_start = self._thought_end
        self._emit("reasoning.delta", text=delta)

    async def on_text(self, delta: str) -> None:
        self._gap = True
        self._emit("agent.delta", text=delta, message_id=self._message_id)

    def on_message(self, text: str, message_id: str) -> None:
        self._gap = True
        self._emit("agent.message", text=text, message_id=message_id)

    def on_usage(self, usage: SessionUsage) -> None:
        self._emit("usage.updated", usage=deepcopy(usage))

    async def on_call_args(self, idx: int, tool: Tool | None, args: str) -> None:
        self._emit("call.args", index=idx, tool=tool.name if tool else None, arguments=args)

    async def on_step_end(self, calls: list[ToolCall]) -> None:
        self._emit("step.finished", calls=[call.to_dict() for call in calls])
        self._first_call = True

    def on_step_committed(self, status: str) -> None:
        if self._step_activity:
            summary = summarize(self._step_activity)
            summary["failed"] |= status != "completed"
            self._record("call", gap=self._activity_gap, call=summary)
            self._step_activity = []
        self._emit("step.committed", status=status)

    async def on_tool_start(self, call: ToolCall, tool: Tool | None) -> Callable[[str], None]:
        self._call = call
        self._call_started = monotonic()
        self._emit("call.started", call_id=call.id, tool=call.name, arguments=call.arguments)
        return lambda out: self._emit("call.output", call_id=call.id, text=str(out))

    def on_tool_event(self, name: str, arg: str) -> None:
        if self._call is not None:
            self._emit("call.fn", call_id=self._call.id, name=name, argument=arg)

    async def on_tool_end(self, call: ToolCall, result: ToolResult) -> None:
        thought = (self._thought_end - self._thought_start
                   if self._first_call and self._thought_start is not None else None)
        details = dict(tool=call.name, thought=thought, calls=dict(result.calls),
                       edit_files=sorted(result.edit_files or ()), failed=result.failed,
                       elapsed=monotonic() - self._call_started,
                       size=len(result.encode("utf-8", "replace")), exit=result.exit,
                       line_changes=dict(result.line_changes))
        if not self._step_activity:
            self._activity_gap = self._gap
        self._step_activity.append(details)
        self._gap = self._first_call = False
        self._call = None
        self._emit("call.finished", call_id=call.id, text=str(result), **details)

    async def on_note(self, text: str, error: bool = False) -> None:
        self._emit("note", text=text, error=error)


class Giorlib:
    """One active session at a time; use as an async context manager."""

    def __init__(self, cwd: str | Path | None = None, *, db_path: str | Path = DB_PATH,
                 plugins_file: str | Path | None = None,
                 default_plugins: tuple[str, ...] = ()) -> None:
        self.cwd = str(Path(cwd if cwd is not None else Path.cwd()).resolve())
        self._db_path = Path(db_path).expanduser()
        self._plugins_file = plugins_file
        self._default_plugins = default_plugins
        self.active: ActiveSession | None = None
        self._lifecycle = asyncio.Lock()
        self._skip_grace: asyncio.Event | None = None
        self._exit_task: asyncio.Task | None = None
        self._entered = False

    async def __aenter__(self) -> Giorlib:
        if self._entered or (self._exit_task is not None and not self._exit_task.done()):
            raise RuntimeError("Giorlib is already open or closing")
        self._exit_task = None
        self._store = Store(self._db_path)
        try:
            self._plugins = (load_plugins(Path(self._plugins_file).expanduser(), default_enabled=self._default_plugins)
                             if self._plugins_file is not None else None)
        except BaseException:
            self._store.close()
            raise
        self.session = Sessions(self._store, self.cwd, lambda: self.active._agent.step_id if self.active else None)
        self.provider = Providers(self._store)
        self._entered = True
        self._publish("app.started", cwd=self.cwd)
        return self

    async def filepick(self) -> list[tuple[str, str]]:
        """Collect enabled plugins' display labels and paths for an interactive picker."""
        return await self._plugins.filepick() if self._plugins is not None else []

    def _publish(self, kind: str, active: ActiveSession | None = None, **data) -> None:
        if self._plugins is not None:
            session = active._plugin_session if active is not None else None
            self._plugins.publish(kind, data, session_id=session.session_id if session else None, session=session)

    async def __aexit__(self, *exc) -> None:
        if self._exit_task is None and self._entered:
            self._entered = False  # reject work before waiting for an in-flight transition
            self._exit_task = asyncio.create_task(self._retire())
        if self._exit_task is not None:
            await asyncio.shield(self._exit_task)

    async def _retire(self) -> None:
        async with self._lifecycle:
            try:
                if self.active is not None:
                    active, self.active = self.active, None
                    await active._close("exit")
            finally:
                try:
                    if self._plugins is not None:
                        self._publish("app.quit")
                        await self._plugins.close()
                finally:
                    self._store.close()

    async def start(self, sid: str, *, reason: str | None = None) -> ActiveSession:
        if reason not in (None, "new", "resume"):
            raise ValueError("Invalid session start reason")
        async with self._lifecycle:
            if not self._entered:
                raise RuntimeError("Giorlib is not open")
            previous = self.active
            if previous is not None and previous.busy:
                raise RuntimeError("Cannot switch sessions while a turn is running")
            if previous is not None and previous.info.id == sid and reason is None:
                return previous
            session = self.session._require(sid)
            if session.cwd is None:
                session.cwd = self.cwd
            if not Path(session.cwd).is_dir():
                raise NotADirectoryError(session.cwd)
            active = ActiveSession(self, session)
            event = reason or ("resume" if previous else "start")
            try:
                await asyncio.to_thread(_restore_images, active._agent.history)
                # Prepare the worker before closing the current usable session.
                for tool in active._agent.tools.values():
                    await tool.start()
                if not self._entered:
                    raise RuntimeError("Giorlib is closing")
                if previous is not None:
                    await previous._close(reason or "resume")
                if not self._entered:
                    raise RuntimeError("Giorlib is closing")
            except BaseException:
                for tool in active._agent.tools.values():
                    await tool.close()
                raise
            self.active = active
            self._publish("session.activated", active, reason=event, title=session.title, cwd=session.cwd)
            return active

    async def _deactivate(self, active: ActiveSession) -> None:
        async with self._lifecycle:
            if self.active is active:
                self.active = None
                await active._close("close")
            elif active._closing is not None:
                await asyncio.shield(active._closing)

    async def prompt(self, message: str | UserMessage) -> str:
        if not self._entered or self.active is None or self._lifecycle.locked():
            raise PromptNotAccepted("Start a session before prompting")
        return await self.active._prompt(_prompt_text(message))


def _prompt_text(message: str | UserMessage) -> str:
    text = message.text if isinstance(message, UserMessage) else message
    if not isinstance(text, str):
        raise TypeError("Expected a string or UserMessage")
    if not text.strip():
        raise ValueError("Expected a non-empty user message")
    return text
