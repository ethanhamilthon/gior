"""Discover enabled modules and dispatch callbacks bound to this runtime."""
from __future__ import annotations

import asyncio
import builtins
import keyword
import logging
import tomllib
from collections import defaultdict
from copy import deepcopy
from functools import partial
from importlib.metadata import entry_points
from inspect import Parameter, iscoroutinefunction, isfunction, signature
from pathlib import Path
from types import MappingProxyType, ModuleType
from typing import get_args
from unicodedata import normalize

from giorlib.plugins import api
from giorlib.repl.host import HOST

log = logging.getLogger(__name__)
GROUP = "gior.plugins"
RUNTIME_KINDS = frozenset(get_args(api.RuntimeKind))
EVENT_KINDS = RUNTIME_KINDS | frozenset(get_args(api.LifecycleKind))
RESERVED = set(vars(builtins)) | HOST.keys() | {"PluginFunctionError", "__name__", "__builtins__"}


def _freeze(value):
    if isinstance(value, dict):
        return MappingProxyType({key: _freeze(item) for key, item in value.items()})
    if isinstance(value, list):
        return tuple(map(_freeze, value))
    return value


class EventBus:
    def __init__(self) -> None:
        self._handlers = defaultdict(list)
        self._tasks: set[asyncio.Task[None]] = set()
        self._closed = False
        self._prompt_hooks = {}
        self._file_hooks = {}
        self._repl_hooks = {}
        self.repl_functions = MappingProxyType(self._repl_hooks)

    def add(self, plugin_id: str, module: ModuleType, options: dict) -> None:
        """Validate the whole module before publishing any callbacks."""
        config = _freeze(options)
        pending = {}
        seen = set()
        for fn in vars(module).values():
            if not isfunction(fn) or fn.__module__ != module.__name__ or fn.__qualname__ != fn.__name__ or fn in seen:
                continue
            seen.add(fn)
            for kind, name in getattr(fn, "__gior_hooks__", ()):
                if iscoroutinefunction(fn) != (kind != "filepick"):
                    raise TypeError(f"invalid callback type for {fn.__name__}")
                label = name if name is not None else kind
                sig = signature(fn)
                if kind == "repl":
                    if (not isinstance(name, str) or not name.isidentifier() or normalize("NFKC", name) != name
                            or keyword.iskeyword(name) or name in RESERVED or name in self._repl_hooks):
                        raise ValueError(f"invalid or conflicting REPL name: {name!r}")
                    first = next(iter(sig.parameters.values()), None)
                    if first is None or first.kind != Parameter.POSITIONAL_ONLY:
                        raise TypeError(f"{name}: config must be positional-only")
                else:
                    if kind == "event" and (not isinstance(name, str) or name not in EVENT_KINDS):
                        raise ValueError(f"unknown event: {name!r}")
                    sig.bind(config, *(() if kind == "filepick" else (None,)))
                key = kind, name
                if key in pending:
                    raise ValueError(f"duplicate registration: {label!r}")
                pending[key] = partial(fn, config)
        for (kind, name), callback in pending.items():
            if kind == "event":
                self._handlers[name].append((plugin_id, callback))
            elif kind == "prompt":
                self._prompt_hooks[plugin_id] = callback
            elif kind == "filepick":
                self._file_hooks[plugin_id] = callback
            elif kind == "repl":
                self._repl_hooks[name] = callback

    async def prompt_sections(self, ctx: api.PromptContext) -> list[str]:
        sections = []
        for name, hook in sorted(self._prompt_hooks.items()):
            try:
                value = await asyncio.wait_for(hook(ctx), 2)
                if value is not None and not isinstance(value, str):
                    raise TypeError("expected text or None")
                if value and value.strip():
                    sections.append(value.strip())
            except Exception as exc:
                log.warning("Plugin %s system_prompt failed: %s", name, type(exc).__name__)
        return sections

    async def filepick(self) -> list[tuple[str, str]]:
        async def collect(name, hook):
            try:
                value = await asyncio.wait_for(asyncio.to_thread(hook), 2)
                if not isinstance(value, dict):
                    raise TypeError("expected a dictionary")
                return [(label, path) for label, path in value.items()
                        if isinstance(label, str) and label.strip() and isinstance(path, str)]
            except Exception as exc:
                log.warning("Plugin %s filepick failed: %s", name, type(exc).__name__)
                return []

        results = await asyncio.gather(*(collect(name, hook) for name, hook in sorted(self._file_hooks.items())))
        return [pair for result in results for pair in result]

    def publish(self, kind: str, data: dict, *, session_id: str | None = None,
                turn_id: str | None = None, step_id: str | None = None, seq: int | None = None,
                session: api.PluginSession | None = None) -> None:
        if not self._closed:
            for plugin_id, handler in self._handlers.get(kind, ()):
                event = api.Event(kind, deepcopy(data), session_id, turn_id, step_id, seq, session)
                self._schedule(plugin_id, handler, event)

    def _schedule(self, plugin_id, handler, event) -> None:
        task = asyncio.create_task(self._dispatch(plugin_id, handler, event))
        self._tasks.add(task)
        task.add_done_callback(self._tasks.discard)

    @staticmethod
    async def _dispatch(plugin_id: str, handler: api.Handler, event: api.Event) -> None:
        try:
            await handler(event)
        except Exception:
            log.exception("Plugin %s failed handling %s", plugin_id, event.kind)

    async def close(self, timeout: float = 0.5) -> None:
        """Give pending handlers a short grace period on process exit only."""
        self._closed = True
        if self._tasks:
            _, pending = await asyncio.wait(self._tasks, timeout=timeout)
            for task in pending:
                task.cancel()
            if pending:
                # In-process plugin cancellation is cooperative; don't await it
                # without a bound during runtime retirement.
                await asyncio.wait(pending, timeout=0)


def load_plugins(path: Path, *, default_enabled: tuple[str, ...] = ()) -> EventBus:
    bus = EventBus()
    try:
        with path.open("rb") as file:
            config = tomllib.load(file).get("plugins", {})
        if not isinstance(config, dict):
            raise ValueError("plugins must be a TOML table")
    except FileNotFoundError:
        config = {}
    except (OSError, ValueError) as exc:
        log.warning("Cannot read plugin config %s: %s", path, exc)
        return bus

    defaults = set(default_enabled)
    settings_by_name = dict.fromkeys(default_enabled, {}) | config
    enabled = {name: settings for name, settings in settings_by_name.items()
               if isinstance(settings, dict) and settings.get("enabled", name in defaults) is True}
    if not enabled:
        return bus
    installed = defaultdict(list)
    for entry in entry_points(group=GROUP):
        if entry.name in enabled and entry.group == GROUP:
            installed[entry.name].append(entry)
    for name, settings in sorted(enabled.items()):
        matches = installed[name]
        if len(matches) != 1:
            log.warning("Plugin %s: %s", name, "duplicate entry points" if matches else "not installed")
            continue
        try:
            options = settings.get("config", {})
            if not isinstance(options, dict):
                raise ValueError("config must be a TOML table")
            entry = matches[0]
            if entry.attr or entry.extras:
                raise ValueError("plugin entry point must target a module")
            module = entry.load()
            if not isinstance(module, ModuleType):
                raise TypeError("plugin entry point must load a module")
            bus.add(name, module, options)
        except Exception:
            log.exception("Cannot load plugin %s", name)
    return bus
