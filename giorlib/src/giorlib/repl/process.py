"""Async wrapper around the REPL worker subprocess."""
from __future__ import annotations

import asyncio, codecs, json, os, signal, socket, sys, uuid
from contextlib import ExitStack
from dataclasses import dataclass, field
from typing import Callable

from giorlib.repl.bridge import HostBridge
from giorlib.utils.process_identity import process_identity
from giorlib.utils.processes import CleanupIncomplete, close_groups, group_leader, signal_group

WORKER_MODULE = "giorlib.repl.worker"

OnEvent = Callable[[str, str], None]  # (host function name, its first argument)


@dataclass
class RunResult:
    output: str
    images: list[dict] = field(default_factory=list)
    calls: dict[str, int] = field(default_factory=dict)  # host function -> number of calls
    error: bool = False                                  # the code raised
    exit: int | None = None                              # exit code of the last sh()
    edit_files: set[str] = field(default_factory=set)
    line_changes: dict[str, tuple[int, int]] = field(default_factory=dict)


class Repl:
    def __init__(self, cwd: str | None = None, *, functions=None) -> None:
        self.cwd = cwd
        self.functions = dict(functions or {})
        self._bridge: HostBridge | None = None
        self.proc: asyncio.subprocess.Process | None = None
        self.marker = "__REPL_DONE_" + uuid.uuid4().hex + "__"
        self.busy = False
        self._interrupt_timer: asyncio.TimerHandle | None = None
        self._interrupted = False
        self._close_task: asyncio.Task | None = None
        self._shell_groups: dict[int, dict[int, int]] = {}
        self._worker_witness: dict[int, int] = {}
        self.on_event: OnEvent | None = None
        self._events: asyncio.Task | None = None
        self._drained = asyncio.Event()
        self._transport: asyncio.ReadTransport | None = None
        self._output_transport: asyncio.ReadTransport | None = None
        self._output: asyncio.StreamReader | None = None

    async def start(self) -> None:
        # Keep read endpoints independent of Process.wait(): descendants can hold
        # their write endpoints open long after the worker exits.
        with ExitStack() as writers, ExitStack() as readers:
            async def pipe():
                read_fd, write_fd = os.pipe()
                writers.callback(os.close, write_fd)
                file = os.fdopen(read_fd, "rb", 0)
                readers.callback(file.close)
                reader = asyncio.StreamReader()
                transport, _ = await asyncio.get_running_loop().connect_read_pipe(
                    lambda: asyncio.StreamReaderProtocol(reader), file)
                readers.callback(transport.close)
                return reader, transport, write_fd

            events, event_transport, event_fd = await pipe()
            output, output_transport, output_fd = await pipe()
            args = [self.marker, str(event_fd)]
            fds = [event_fd]
            if self.functions:
                parent, child = socket.socketpair()
                readers.callback(parent.close)
                writers.callback(child.close)
                fds.append(child.fileno())
                args.extend((str(child.fileno()), json.dumps(list(self.functions))))
            self.proc = await asyncio.create_subprocess_exec(
                sys.executable, "-u", "-m", WORKER_MODULE, *args,
                stdin=asyncio.subprocess.PIPE, stdout=output_fd,
                stderr=asyncio.subprocess.STDOUT, pass_fds=fds, cwd=self.cwd, start_new_session=True,
            )
            if self.functions:
                self._bridge = HostBridge(parent, self.functions, self.proc)
            self._worker_witness = group_leader(self.proc.pid)
            self._close_task = None
            readers.pop_all()  # ownership passes to the read transports
            self._transport = event_transport
            self._output_transport = output_transport
            self._output = output
            self._events = asyncio.create_task(self._read_events(events))

    async def _read_events(self, reader: asyncio.StreamReader) -> None:
        try:
            while line := await reader.readline():
                try:
                    ev = json.loads(line)
                except ValueError:
                    continue
                if group := ev.get("shell_group"):
                    if group > 0:
                        self._shell_groups[group] = {int(pid): stamp for pid, stamp in ev["witnesses"].items()}
                    else:
                        self._shell_groups.pop(-group, None)
                    continue
                if ev.get("done"):
                    self._drained.set()
                    continue
                if self.on_event is not None:
                    try:
                        self.on_event(ev.get("call", ""), ev.get("arg", ""))
                    except Exception:
                        pass
        finally:
            self._drained.set()

    def _begin_close(self):
        if self._close_task is None:
            self._close_task = asyncio.create_task(self._stop())
        return self._close_task

    async def stop(self) -> None:
        await asyncio.shield(self._begin_close())

    async def _stop(self) -> None:
        if self._interrupt_timer is not None:
            self._interrupt_timer.cancel()
            self._interrupt_timer = None
        if self._bridge is not None:
            self._bridge.close()
            self._bridge = None
        proc = self.proc
        if self._output_transport is not None:
            self._output_transport.close()
            self._output_transport = None
        try:
            try:
                if proc is not None:
                    if proc.stdin is not None and not proc.stdin.is_closing():
                        proc.stdin.transport.abort()
                    await close_groups({proc.pid: self._worker_witness})
                    await asyncio.wait_for(proc.wait(), timeout=0.25)
            finally:
                if self._events is not None:
                    _, pending = await asyncio.wait((self._events,), timeout=0.1)
                    for task in pending:
                        task.cancel()
                # Stop the worker before taking the final snapshot of its groups.
                await close_groups(self._shell_groups)
        except TimeoutError as exc:
            raise CleanupIncomplete("Could not reap REPL worker") from exc
        finally:
            self._events = None
            self._shell_groups.clear()
            self.proc = None
            self._output = None
            if self._transport is not None:
                self._transport.close()
                self._transport = None

    async def restart(self) -> None:
        await self.stop()
        await self.start()

    def interrupt(self) -> None:
        if self._interrupted or not self.busy:
            return
        self._interrupted = True
        if self._bridge is not None:
            self._bridge.close()
        if self.proc is not None and self.proc.returncode is None:
            stamp = self._worker_witness.get(self.proc.pid)
            if process_identity(self.proc.pid) == (self.proc.pid, stamp):
                signal_group(self.proc.pid, signal.SIGINT)
            self._interrupt_timer = asyncio.get_running_loop().call_later(0.5, self._begin_close)

    async def run(self, code: str, on_output: Callable[[str], None],
                  on_event: OnEvent | None = None) -> RunResult:
        """Runs `code`; output streams to `on_output`, host function calls to `on_event`."""
        self.busy, self._interrupted, self.on_event = True, False, on_event
        end = "\n" + self.marker + " "
        dec = codecs.getincrementaldecoder("utf-8")("replace")
        buf = ""
        try:
            if not self.proc or self.proc.returncode is not None:
                await self.restart()
            if self._interrupted:
                return RunResult("[REPL state was reset]", error=True)
            assert self.proc and self.proc.stdin and self._output
            output = self._output
            self._drained.clear()
            request = {"code": code}
            if self._bridge is not None:
                self._bridge.run_id = request["run_id"] = uuid.uuid4().hex
            self.proc.stdin.write((json.dumps(request) + "\n").encode())
            await self.proc.stdin.drain()
            while True:
                data = await output.read(65536)
                if not data:  # process died
                    await self.stop()
                    buf += "\n[REPL process exited — state was reset]"
                    on_output(buf)
                    return RunResult(buf, error=True)
                scan = max(0, len(buf) - len(end))
                buf += dec.decode(data)
                if (i := buf.find(end, scan)) >= 0:
                    out, meta = buf[:i], buf[i + len(end):]
                    on_output(out)
                    while "\n" not in meta:  # rest of the marker line: JSON metadata
                        if not (data := await output.read(65536)):
                            break
                        meta += dec.decode(data)
                    try:
                        m = json.loads(meta.split("\n", 1)[0])
                    except ValueError:
                        m = {}
                    await self._drained.wait()
                    if self._interrupted:
                        out += "\n[REPL state was reset]"
                        on_output(out)
                    return RunResult(out, m.get("images") or [], m.get("calls") or {},
                                     bool(m.get("error")), m.get("exit"), set(m.get("edit_files", [])),
                                     m.get("line_changes", {}))
                shown = buf  # hide a partially received marker
                for k in range(len(end) - 1, 0, -1):
                    if buf.endswith(end[:k]):
                        shown = buf[:-k]
                        break
                on_output(shown)
        finally:
            if self._bridge is not None:
                self._bridge.end()
            self.busy, self.on_event = False, None
            if self._interrupted:
                await self.stop()
