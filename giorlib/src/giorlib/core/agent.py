"""Agent: owns the session (settings + history) and runs the tool loop. UI-agnostic."""
from __future__ import annotations

from asyncio import CancelledError, Task, create_task, to_thread, wait
from dataclasses import dataclass
from os import getcwd
from os.path import realpath
from pathlib import Path
from time import perf_counter
from typing import Callable, Protocol
from uuid import uuid4

from openai import AsyncOpenAI

from giorlib.config import MAX_TOOL_OUTPUT
from giorlib.core.types import ToolCall
from giorlib.llm.base import Backend
from giorlib.llm.factory import make_backend, make_client
from giorlib.metrics import SessionUsage, StepMetrics, record
from giorlib.plugins import EventBus
from giorlib.plugins.api import PromptContext
from giorlib.prompts import system_prompt
from giorlib.store import Provider, Session, Store
from giorlib.store.history import for_model
from giorlib.tools.base import Tool, ToolResult
from giorlib.utils.images import load_image
from giorlib.utils.text import clip
from giorlib.utils.processes import CleanupIncomplete


def _restore_images(history: list[dict]) -> None:
    for message in history:
        if message["role"] != "tool":
            continue
        images = []
        modes = message.pop("_image_modes", {})
        for index, path in enumerate(message.pop("image_paths", [])):
            try:
                image, _ = load_image(Path(path), modes.get(str(index), "auto"))
            except (OSError, TypeError, ValueError):
                continue  # a missing or invalid attachment must not prevent resume
            images.append(image)
        if images:
            message["images"] = images


@dataclass(frozen=True, slots=True)
class Input:
    text: str
    accepted: Callable[[str], None] | None = None


class AgentEvents(Protocol):
    """Implemented by a frontend (TUI, CLI, tests...)."""

    def on_status(self, status: str) -> None: ...
    async def on_step_start(self, message_id: str) -> None: ...
    async def on_reasoning(self, delta: str) -> None: ...
    async def on_text(self, delta: str) -> None: ...
    async def on_call_args(self, idx: int, tool: Tool | None, args: str) -> None: ...
    async def on_step_end(self, calls: list[ToolCall]) -> None: ...
    async def on_tool_start(self, call: ToolCall, tool: Tool | None) -> Callable[[str], None]: ...
    def on_tool_event(self, name: str, arg: str) -> None: ...  # sub-operation of the running tool
    async def on_tool_end(self, call: ToolCall, result: ToolResult) -> None: ...
    async def on_note(self, text: str, error: bool = False) -> None: ...
    def take_steering(self) -> list[Input] | None: ...


class Agent:
    def __init__(self, store: Store, tools: list[Tool], events: AgentEvents,
                 *, plugins: EventBus | None = None,
                 session: Session | None = None) -> None:
        self.store = store
        self.tools = {t.name: t for t in tools}
        self.events = events
        self.plugins = plugins
        self.prompt_context: Callable[[], PromptContext] | None = None
        self._request: Task | None = None
        self._partial_text: list[str] = []
        self.busy = False
        self.step_id: str | None = None
        self._stop = False
        self.session: Session = session if session is not None else self._initial_session()
        self.history: list[dict] = store.messages(self.session.id)
        self.usage = store.load_usage(self.session.id)
        self._client: AsyncOpenAI | None = None
        self._connection: tuple | None = None
        self._backend: Backend | None = None

    # ---- session management
    def _initial_session(self) -> Session:
        """Reuse the last session if it is empty, else start a new one with the same settings."""
        last = self.store.last_session(cwd=getcwd())
        if last and self.store.count_messages(last.id) == 0:
            return last
        last = last or self.store.last_session()
        if last:
            return self.store.create_session(last.provider, last.model, last.effort)
        return self.store.create_session()

    async def new_session(self) -> Session:
        s = self.session
        if self.history:
            self.session = self.store.create_session(s.provider, s.model, s.effort)
        self.history = []
        self.usage = SessionUsage()
        self.step_id = None
        for t in self.tools.values():
            await t.reset()
        return self.session

    async def resume_session(self, sid: str) -> Session | None:
        if self.busy:
            raise RuntimeError("Cannot switch sessions while a turn is running")
        if sid == self.session.id:
            return self.session
        session = self.store.get_session(sid)
        if session is None or session.cwd != realpath(getcwd()) or not (history := self.store.messages(sid)):
            return None
        if session.provider != self.session.provider:
            await self._close_client()
        for t in self.tools.values():
            await t.reset()
        await to_thread(_restore_images, history)
        self.session, self.history = session, history
        self.step_id = None
        self.usage = self.store.load_usage(sid)
        self._stop = False
        return session

    def rename_session(self, title: str) -> None:
        title = title.strip()
        if not title or len(title.splitlines()) != 1:
            raise ValueError("Session title must be a non-empty single line")
        if title == self.session.title:
            return
        self.session.title = title
        self.store.update_session(self.session)
        if notify := getattr(self.events, "on_rename", None):
            notify(title)

    @property
    def provider(self) -> Provider | None:
        return self.store.get_provider(self.session.provider) if self.session.provider else None

    async def set_provider(self, name: str | None) -> None:
        reset = name != self.session.provider or (p := self.store.get_provider(name or "")) is None or (
            self._connection is not None and self._connection != self._connection_settings(p)
        )
        if reset:
            await self._close_client()
            self.usage.context = None
        self.session.provider = name
        self.store.update_session(self.session, reset_context=reset)

    def set_model(self, model: str | None) -> None:
        reset = model != self.session.model
        if reset:
            self.usage.context = None
        self.session.model = model
        self.store.update_session(self.session, reset_context=reset)

    def set_effort(self, effort: str | None) -> None:
        self.session.effort = effort
        self.store.update_session(self.session)

    def _append(self, msg: dict, mid: str | None = None) -> str:
        mid = self.store.add_message(self.session.id, msg, step_id=self.step_id, mid=mid)
        self.history.append(msg)
        return mid

    # ---- lifecycle
    async def start(self) -> None:
        for t in self.tools.values():
            await t.start()

    @staticmethod
    def _connection_settings(p: Provider) -> tuple:
        return p.name, p.base, p.proto, p.resolved_key(), p.headers

    async def _close_client(self) -> None:
        client, self._client = self._client, None
        self._connection = self._backend = None
        if client is not None:
            await client.close()

    async def _get_backend(self, p: Provider, model: str) -> Backend:
        connection = self._connection_settings(p)
        if self._client is None or self._connection != connection:
            await self._close_client()
            self._client = make_client(p)
            self._connection = connection
        prompt = system_prompt(self.session.cwd)
        if self.plugins is not None:
            ctx = (self.prompt_context() if self.prompt_context is not None
                   else PromptContext(self.session.cwd or getcwd(), self.session.id))
            self._request = task = create_task(self.plugins.prompt_sections(ctx))
            try:
                prompt = "\n\n".join([prompt, *(await task)])
            except CancelledError:
                if not self._stop:
                    raise
            finally:
                self._request = None
        settings = model, self.session.effort, prompt, [t.schema for t in self.tools.values()]
        backend = self._backend
        if backend is None or backend.settings != settings:
            self._backend = backend = make_backend(self._client, p.proto, *settings)
        return backend

    async def close(self, *, close_plugins: bool = True) -> None:
        try:
            client = create_task(self._close_client())
            try:
                failures = []
                for tool in self.tools.values():
                    try:
                        await tool.close()
                    except Exception as exc:
                        failures.append(exc)
                done, _ = await wait((client,), timeout=0.25)
                if not done:
                    raise CleanupIncomplete("Provider client did not close")
                client.result()
                if failures:
                    raise CleanupIncomplete("Tool cleanup failed") from failures[0]
            finally:
                if not client.done():
                    client.cancel()
        finally:
            if close_plugins and self.plugins is not None:
                await self.plugins.close()

    def stop(self) -> None:
        if self.busy and not self._stop:
            self._stop = True
            if self._request is not None:
                self._request.cancel()
            for t in self.tools.values():
                t.interrupt()

    # ---- StreamSink (used by backends)
    @property
    def stop_requested(self) -> bool:
        return self._stop

    def on_retry(self, attempt: int, total: int, delay: float) -> None:
        self.events.on_status(f"Retrying model request ({attempt}/{total}) in {delay:.2f}s…")

    async def on_reasoning(self, delta: str) -> None:
        await self.events.on_reasoning(delta)

    async def on_text(self, delta: str) -> None:
        self._partial_text.append(delta)
        await self.events.on_text(delta)

    async def on_call_args(self, idx: int, name: str, args: str) -> None:
        await self.events.on_call_args(idx, self.tools.get(name), args)

    # ---- loop
    def check_ready(self) -> str | None:
        """Returns an error message if the session can't run yet."""
        if not self.session.provider:
            return "No provider for this session — use /connect"
        if (provider := self.provider) is None:
            return f"Provider {self.session.provider!r} no longer exists — use /connect"
        try:
            provider.resolved_key()
        except ValueError as exc:
            return str(exc)
        if not self.session.model:
            return "No model for this session — use /model"
        return None

    async def _step(self, backend: Backend, origin: list) -> list[ToolCall]:
        assert self.step_id is not None
        self.events.on_status("thinking…")
        message_id = uuid4().hex
        await self.events.on_step_start(message_id)
        calls: list[ToolCall] = []
        self._partial_text.clear()
        try:
            metrics = StepMetrics()
            try:
                if self._stop:
                    raise CancelledError
                self._request = create_task(backend.measure_step(for_model(self.history, origin), self, metrics))
                try:
                    msg = await self._request
                except CancelledError:
                    metrics.outcome = "interrupted"
                    raise
                finally:
                    self._request = None
            finally:
                self.store.save_step_usage(self.step_id, metrics)
                self.usage.add(metrics)
                record("model_step", session=self.session.id, provider=self.session.provider,
                       model=backend.model, effort=backend.effort, outcome=metrics.outcome,
                       input_tokens=metrics.input_tokens, output_tokens=metrics.output_tokens,
                       cached_tokens=metrics.cached_tokens, request_bytes=metrics.request_bytes,
                       first_output_ms=metrics.first_output_ms, stream_ms=metrics.stream_ms)
            if notify := getattr(self.events, "on_usage", None):
                notify(self.usage)
            if msg is not None:
                if msg.get("raw"):
                    msg["_origin"] = origin
                mid = self._append(msg, message_id)
                if msg.get("content") and (notify := getattr(self.events, "on_message", None)):
                    notify(msg["content"], mid)
                calls = [ToolCall(**c) for c in msg.get("tool_calls", [])]
        except (Exception, CancelledError):
            if text := "".join(self._partial_text):
                mid = self._append({"role": "assistant", "content": text}, message_id)
                if notify := getattr(self.events, "on_message", None):
                    notify(text, mid)
            raise
        finally:
            self._partial_text.clear()
            await self.events.on_step_end(calls)
        return calls

    async def _run_tool(self, call: ToolCall) -> ToolResult:
        tool = self.tools.get(call.name)
        on_output = await self.events.on_tool_start(call, tool)
        out = ToolResult(f"[error: unknown tool {call.name!r}]", failed=True)
        is_python = tool is not None and call.name == "python"
        try:
            if tool is None:
                on_output(out)
                return out
            self.events.on_status(f"running {tool.name}…")
            started = perf_counter()
            try:
                r = await tool.run(call.arguments, on_output, self.events.on_tool_event)
            finally:
                record("tool", session=self.session.id, tool=tool.name,
                       duration_ms=(perf_counter() - started) * 1000)
            out = r if isinstance(r, ToolResult) else ToolResult(r)
            if self._stop:
                out = out.with_text(out + "\n[interrupted by user]")
                out.failed = True
                if is_python:
                    await self.events.on_note("Python interrupted; REPL state was reset.")
            return out
        except (Exception, CancelledError) as exc:
            out = ToolResult(f"[{type(exc).__name__}: {exc}]", failed=True)
            raise
        finally:
            await self.events.on_tool_end(call, out)

    def _tool_result(self, call_id: str, output: str, images: list[dict] | None = None) -> None:
        msg: dict = {"role": "tool", "call_id": call_id, "content": output}
        if images:
            msg["images"] = images
        self._append(msg)

    def _begin_step(self, kind: str, turn_id: str, inputs: list[Input]) -> None:
        self.step_id, ids = self.store.begin_step(self.session.id, kind, turn_id, [i.text for i in inputs])
        self.history.extend({"role": "user", "content": i.text} for i in inputs)
        for item, mid in zip(inputs, ids):
            if notify := getattr(self.events, "on_user", None):
                notify(item.text, kind == "steer", mid)
            if item.accepted:
                item.accepted(mid)

    async def _run_calls(self, calls: list[ToolCall]) -> None:
        for i, call in enumerate(calls):
            if self._stop:
                self._tool_result(call.id, "[skipped: interrupted by user]")
                continue
            try:
                out = await self._run_tool(call)
            except (Exception, CancelledError):
                self._tool_result(call.id, "[tool did not complete]")
                for skipped in calls[i + 1:]:
                    self._tool_result(skipped.id, "[skipped: previous tool did not complete]")
                raise
            self._tool_result(call.id, clip(out, MAX_TOOL_OUTPUT) or "(no output)", out.images)

    async def run(self, inputs: str | list[Input], *, turn_id: str | None = None) -> tuple[str, str | None]:
        self.busy, self._stop = True, False
        self.step_id = None
        turn_id = turn_id or uuid4().hex
        try:
            if err := self.check_ready():
                await self.events.on_note(err, error=True)
                return "failed", err
            p = self.provider
            model = self.session.model
            assert p is not None and model is not None
            origin = [p.name, model, p.proto, p.base]
            messages = [Input(inputs)] if isinstance(inputs, str) else inputs
            if not self.session.title and (lines := messages[0].text.strip().splitlines()):
                self.rename_session(lines[0][:80])
            kind = "user"
            backend = None
            while not self._stop:
                self._begin_step(kind, turn_id, messages)
                assert self.step_id is not None
                status = "failed"
                try:
                    if backend is None:
                        backend = await self._get_backend(p, model)
                    if self._stop:
                        status = "stopped"
                        break
                    calls = await self._step(backend, origin)
                    await self._run_calls(calls)
                    status = "stopped" if self._stop else "completed"
                except CancelledError:
                    status = "stopped"
                    raise
                except Exception:
                    if self._stop:
                        status = "stopped"
                        break
                    raise
                finally:
                    self.store.finish_step(self.step_id, status)
                    if notify := getattr(self.events, "on_step_committed", None):
                        notify(status)
                if self._stop:
                    break
                steering = self.events.take_steering()
                if steering:
                    kind, messages = "steer", steering
                elif calls:
                    kind, messages = "output", []
                else:
                    break
            if self._stop:
                await self.events.on_note("Interrupted.")
                return "stopped", None
            return "completed", None
        except Exception as e:
            error = f"{type(e).__name__}: {e}"
            await self.events.on_note(f"Error: {error}", error=True)
            return "failed", error
        finally:
            self.busy = False
            self.events.on_status("ready")
