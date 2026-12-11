"""Bridge Gior lifecycle events to Herdr's pane reporting CLI."""
from __future__ import annotations

import asyncio
import logging
import os
import shutil
from time import monotonic_ns
from weakref import WeakValueDictionary

from giorlib.plugins.api import Event, on

from giorlib.utils.processes import run_command

log = logging.getLogger(__name__)
_locks = WeakValueDictionary()


async def _send(executable: str, *args: str) -> None:
    result = await run_command(executable, *args, timeout=1, stderr_limit=8192)
    if result.returncode:
        raise RuntimeError(result.stderr.decode(errors="replace").strip() or f"Herdr exited with {result.returncode}")


@on("session.activated")
@on("session.renamed")
@on("app.quit")
@on("turn.started")
@on("turn.finished")
@on("call.started")
@on("call.finished")
async def report(config, event: Event) -> None:
    if not (pane := os.environ.get("HERDR_PANE_ID")):
        return
    executable = shutil.which(config.get("executable", "herdr"))
    if executable is not None:
        key = (asyncio.get_running_loop(), pane)
        lock = _locks.get(key)
        if lock is None:
            _locks[key] = lock = asyncio.Lock()
        async with lock:
            await send_event(event, pane, executable, monotonic_ns())


async def send_event(event: Event, pane: str, executable: str, seq: int) -> None:
    common = ("--source", "gior", "--agent", "gior", "--seq", str(seq))
    if event.kind == "app.quit":
        await _send(executable, "pane", "release-agent", pane, *common)
        return

    if event.kind == "session.renamed":
        await report_title(event, common, pane, executable)
        return

    state, message = "idle", "Gior"
    if event.kind == "turn.started":
        state, message = "working", "Thinking"
    elif event.kind in ("call.started", "call.finished"):
        state = "working"
        message = "Running Python" if event.kind == "call.started" else "Thinking"

    await _send(executable, "pane", "report-agent", *common, "--state", state,
                "--message", message, "--agent-session-id", event.session_id, pane)

    if event.kind == "session.activated" and "title" in event.data:
        await report_title(event, common, pane, executable)

async def report_title(event: Event, common: tuple[str, ...], pane: str, executable: str) -> None:
    # Display metadata is separate from lifecycle reporting, so renaming
    # never changes the agent's working/idle state.
    title = event.data["title"]
    if isinstance(title, str) and title:
        args = ("--title", title, "--token", f"title={title}")
    else:
        args = ("--clear-title", "--clear-token", "title")
    await _send(executable, "pane", "report-metadata", pane, *common,
                "--applies-to-source", "gior", *args)
