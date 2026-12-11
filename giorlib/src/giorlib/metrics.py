"""Per-request measurements. Missing provider counters stay unknown (not zero)."""
from __future__ import annotations

from contextvars import ContextVar
from dataclasses import dataclass, field
import json
import logging
from time import perf_counter


@dataclass
class StepMetrics:
    input_tokens: int | None = None
    output_tokens: int | None = None
    cached_tokens: int | None = None
    request_bytes: int | None = None
    first_output_ms: float | None = None
    stream_ms: float | None = None
    outcome: str = "error"
    started: float = field(default_factory=perf_counter)

    def first_output(self) -> None:
        if self.first_output_ms is None:
            self.first_output_ms = (perf_counter() - self.started) * 1000

    def capture_usage(self, usage, input_field: str, output_field: str) -> None:
        if usage is None:
            return
        self.input_tokens = getattr(usage, input_field, None)
        self.output_tokens = getattr(usage, output_field, None)
        details = getattr(usage, f"{input_field}_details", None)
        self.cached_tokens = getattr(details, "cached_tokens", None)
        if self.cached_tokens is None and input_field == "prompt_tokens":
            self.cached_tokens = getattr(usage, "prompt_cache_hit_tokens", None)  # DeepSeek
        if self.cached_tokens is not None and (
            self.cached_tokens < 0 or (self.input_tokens is not None
                                      and self.cached_tokens > self.input_tokens)
        ):
            self.cached_tokens = None


active_step: ContextVar[StepMetrics | None] = ContextVar("active_step", default=None)


log = logging.getLogger("giorlib.metrics")


def configure_metrics(path: str) -> None:
    handler = logging.FileHandler(path, encoding="utf-8")
    log.addHandler(handler)
    log.setLevel(logging.INFO)
    log.propagate = False


def record(event: str, **fields) -> None:
    if log.isEnabledFor(logging.INFO):
        log.info("%s", json.dumps(dict(event=event, **fields)))


@dataclass
class SessionUsage:
    uncached_input: int | None = None
    input: int | None = None          # full prompt tokens, cache reads included
    cache_base: int = 0               # prompt tokens of steps that reported cache usage
    output: int | None = None
    cached: int | None = None
    context: int | None = None
    requests: int = 0
    uncached_samples: int = 0
    output_samples: int = 0
    cache_samples: int = 0
    input_samples: int = 0

    def add(self, step: StepMetrics) -> None:
        self.requests += 1
        i, o, c = step.input_tokens, step.output_tokens, step.cached_tokens
        if c is not None:
            self.cached = (self.cached or 0) + c
            self.cache_samples += 1
        if i is not None:
            self.input = (self.input or 0) + i
            self.input_samples += 1
        if i is not None and c is not None:
            self.uncached_input = (self.uncached_input or 0) + i - c
            self.uncached_samples += 1
            self.cache_base += i
        if o is not None:
            self.output = (self.output or 0) + o
            self.output_samples += 1
        self.context = i + o if i is not None and o is not None else None

    @property
    def cache_ratio(self) -> float | None:
        return self.cached / self.cache_base if self.cache_base and self.cached is not None else None
