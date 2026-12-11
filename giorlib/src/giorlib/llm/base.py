"""Backend interface: converts neutral history to the wire format and streams one step."""
from __future__ import annotations

import asyncio
import random
from collections.abc import Callable, Iterator
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
from time import perf_counter
from typing import Protocol

from httpx2 import TransportError
from openai import APIConnectionError, APIStatusError, APITimeoutError, AsyncOpenAI

from giorlib.metrics import StepMetrics, active_step, record


class StreamSink(Protocol):
    """What an LLM backend talks to while streaming one step."""

    @property
    def stop_requested(self) -> bool: ...
    async def on_reasoning(self, delta: str) -> None: ...
    async def on_text(self, delta: str) -> None: ...
    async def on_call_args(self, idx: int, name: str, args: str) -> None: ...


def with_tool_images(history: list[dict], image_message: Callable[[list[dict]], dict]) -> Iterator[dict]:
    """Emit attachments as a synthetic user message after each group of tool results."""
    images: list[dict] = []
    for message in history:
        if message["role"] == "tool":
            images.extend(message.get("images", []))
        elif images:
            yield image_message(images)
            images = []
        yield message
    if images:
        yield image_message(images)


MAX_ATTEMPTS = 3
MAX_RETRY_WAIT = 30


class StreamOptionsRejected(Exception):
    pass


def retry_after(exc: APIStatusError) -> float:
    raw = exc.response.headers.get("Retry-After")
    if raw is None:
        return 0
    try:
        return float(raw)
    except ValueError:
        try:
            date = parsedate_to_datetime(raw)
            return (date - datetime.now(timezone.utc)).total_seconds()
        except (ValueError, TypeError, OverflowError):
            return 0


def retry_category(exc: Exception) -> str | None:
    if isinstance(exc, (APITimeoutError, TimeoutError)):
        return "timeout"
    if isinstance(exc, (APIConnectionError, TransportError, ConnectionError)):
        return "connection"
    if isinstance(exc, APIStatusError):
        if exc.status_code == 429 and any(word in str(exc.body).lower() for word in (
                "insufficient_quota", "exceeded your current quota", "quota exhausted", "billing_hard_limit")):
            return None
        if exc.status_code in (408, 429) or 500 <= exc.status_code < 600:
            return f"http_{exc.status_code}"
    if isinstance(exc, StreamOptionsRejected):
        return "stream_options"
    return None


class AttemptSink:
    def __init__(self, sink: StreamSink) -> None:
        self.sink = sink
        self.visible = False

    @property
    def stop_requested(self) -> bool:
        return self.sink.stop_requested

    async def on_reasoning(self, delta: str) -> None:
        self.visible |= bool(delta)
        await self.sink.on_reasoning(delta)

    async def on_text(self, delta: str) -> None:
        self.visible |= bool(delta)
        await self.sink.on_text(delta)

    async def on_call_args(self, idx: int, name: str, args: str) -> None:
        self.visible = True
        await self.sink.on_call_args(idx, name, args)


class Backend:
    def __init__(self, client: AsyncOpenAI, model: str, effort: str | None,
                 system: str, tools: list[dict]) -> None:
        self.client = client
        self.model = model
        self.effort = effort
        self.system = system
        self.tool_schemas = tools  # [{"name", "description", "parameters"}]

    @property
    def settings(self) -> tuple[str, str | None, str, list[dict]]:
        return self.model, self.effort, self.system, self.tool_schemas

    async def measure_step(self, history: list[dict], sink: StreamSink, metrics: StepMetrics) -> dict | None:
        token = active_step.set(metrics)
        try:
            msg = await self._retry_step(history, sink)
            metrics.outcome = "interrupted" if sink.stop_requested else "ok"
            return msg
        finally:
            metrics.stream_ms = (perf_counter() - metrics.started) * 1000
            active_step.reset(token)

    async def _retry_step(self, history: list[dict], sink: StreamSink) -> dict | None:
        for attempt in range(1, MAX_ATTEMPTS + 1):
            if sink.stop_requested:
                raise asyncio.CancelledError
            proxy = AttemptSink(sink)
            try:
                return await self.step(history, proxy)
            except Exception as exc:
                if sink.stop_requested:
                    raise asyncio.CancelledError from None
                category = retry_category(exc)
                if category:
                    record("model_request_attempt", attempt=attempt, category=category)
                if not category or proxy.visible or attempt == MAX_ATTEMPTS:
                    raise
                delay = 0 if category == "stream_options" else random.uniform(0.5, 1) * 2 ** (attempt - 1)
                if isinstance(exc, APIStatusError):
                    delay = max(delay, retry_after(exc))
                if delay > MAX_RETRY_WAIT:
                    raise
                if notify := getattr(sink, "on_retry", None):
                    notify(attempt + 1, MAX_ATTEMPTS, delay)
                await asyncio.sleep(delay)
        raise AssertionError("unreachable retry state")

    async def step(self, history: list[dict], sink: StreamSink) -> dict | None:
        """Stream one response into `sink`. Returns a neutral assistant message (or None)."""
        raise NotImplementedError
