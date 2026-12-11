"""Local JSON-RPC 2.0 over bounded UTF-8 JSON lines."""
from __future__ import annotations

import argparse
import asyncio
import json
import logging
import os
import stat
import sys
from dataclasses import asdict
from pathlib import Path
from uuid import uuid4

from giorlib import EFFORTS, GIOR_HOME, PLUGIN_PACKAGES, VIEW_MAX_BYTES, Giorlib, PromptNotAccepted, Provider, configure_metrics
from giorlib.config import PROTOS
from giorlib.utils.processes import CleanupIncomplete
from giortui.shutdown import Shutdown

log = logging.getLogger(__name__)
FRAME = 4 * 1024 * 1024
PENDING = 32
QUEUE = 8 * 1024 * 1024
WRITE_TIMEOUT = 5
CONTROL = {"turn.stop", "rpc.cancel", "rpc.shutdown"}
METHODS = {
    "rpc.info": (), "rpc.shutdown": (), "rpc.cancel": ("request_id",),
    "session.list": (), "session.new": (), "session.get": ("session_id",),
    "session.start": ("session_id",), "session.close": ("activation_id",), "session.state": (),
    "session.set_provider": ("activation_id", "name"), "session.set_model": ("activation_id", "model"),
    "session.set_effort": ("activation_id", "effort"), "session.rename": ("activation_id", "title"),
    "provider.list": (), "provider.get": ("name",), "provider.save": ("provider",),
    "provider.delete": ("name",), "provider.models": (),
    "prompt.submit": ("activation_id", "text"), "turn.stop": ("activation_id",),
}
OPTIONAL = {"session.list": ("cwd", "limit", "resumable_from"), "session.new": ("cwd", "inherit"),
            "session.start": ("reason",), "provider.models": ("name", "provider")}


class Fault(Exception):
    def __init__(self, message, *, code=-32000, kind=None):
        super().__init__(message)
        self.code, self.kind = code, kind


def invalid_params():
    return Fault("Invalid params", code=-32602)


def valid_id(value):
    return type(value) is int or isinstance(value, str) and bool(value)


def validate(method, p):
    required = set(METHODS[method])
    if not isinstance(p, dict) or not required <= p.keys() <= required.union(OPTIONAL.get(method, ())):
        raise invalid_params()
    nullable = {"cwd", "inherit", "resumable_from", "reason"}
    if method.startswith("session.set_"):
        nullable.update(required - {"activation_id"})
    for k, v in p.items():
        if k == "request_id":
            ok = valid_id(v)
        elif k == "provider":
            ok = isinstance(v, dict)
        elif k == "limit":
            ok = v is None or type(v) is int and 0 <= v < 2**63
        else:
            ok = isinstance(v, str) or v is None and k in nullable
        if not ok:
            raise invalid_params()
    if method == "provider.models" and len(p) != 1:
        raise invalid_params()
    if p.get("reason") not in (None, "new", "resume") or "text" in p and not p["text"].strip():
        raise invalid_params()


def provider_view(p):
    if p is None:
        return None
    return {"name": p.name, "base": p.base, "proto": p.proto, "masked_key": p.masked_key(),
            "key_ref": p.key if p.key and p.key.startswith("$") else None, "headers": sorted(p.headers)}


def provider_input(data, store=None):
    name = data.get("name")
    if not isinstance(name, str) or not name.strip() or data.keys() - {"name", "base", "proto", "key", "headers"}:
        raise invalid_params()
    for k in ("base", "key"):
        if data.get(k) is not None and not isinstance(data[k], str):
            raise invalid_params()
    if data.get("proto", "chat") not in PROTOS:
        raise invalid_params()
    if "headers" in data and (not isinstance(data["headers"], dict) or
                              any(not isinstance(v, str) for v in data["headers"].values())):
        raise invalid_params()
    values = dict(data)
    if store is not None and (old := store.get(name)) is not None:
        values.setdefault("key", old.key)
        values.setdefault("headers", old.headers)
    return Provider(**values)


def snapshot_view(snapshot):
    return {**asdict(snapshot), "transcript": snapshot.transcript, "activity": snapshot.activity}


async def ready(fd, *, write=False):
    loop = asyncio.get_running_loop()
    future = loop.create_future()
    add, remove = (loop.add_writer, loop.remove_writer) if write else (loop.add_reader, loop.remove_reader)
    add(fd, lambda: None if future.done() else future.set_result(None))
    try:
        await future
    finally:
        remove(fd)


class Transport:
    def __init__(self, source, dest):
        self.source, self.dest = source, dest
        self.queue = asyncio.Queue()
        self.bytes = 0
        self.lost = asyncio.Event()
        self.read_regular = stat.S_ISREG(os.fstat(source).st_mode)

    async def frames(self):
        buffer = bytearray()
        discard = False
        while not self.lost.is_set():
            if not self.read_regular:
                await ready(self.source)
            try:
                block = os.read(self.source, 65536)
            except BlockingIOError:
                continue
            if not block:
                break
            parts = block.split(b"\n")
            for i, part in enumerate(parts):
                complete = i < len(parts) - 1
                if not discard:
                    if len(buffer) + len(part) > FRAME:
                        buffer.clear()
                        discard = True
                        yield None
                    else:
                        buffer.extend(part)
                        if complete:
                            yield bytes(buffer)
                            buffer.clear()
                if complete:
                    discard = False
        if buffer and not discard:
            yield bytes(buffer)

    def put(self, frame, *, response=False):
        if self.lost.is_set():
            return
        try:
            data = json.dumps(frame, ensure_ascii=True, allow_nan=False, separators=(",", ":")).encode() + b"\n"
        except (TypeError, ValueError, RecursionError):
            if not response:
                self.lost.set()
                return
            self.error(frame["id"], Fault("Internal error", code=-32603))
            return
        if len(data) - 1 > FRAME:
            if response:
                self.error(frame["id"], Fault("Response exceeds frame limit", kind="response_too_large"))
            else:
                self.lost.set()
        elif self.bytes + len(data) > QUEUE:
            self.lost.set()
        else:
            self.bytes += len(data)
            self.queue.put_nowait(data)

    def result(self, rid, value):
        self.put({"jsonrpc": "2.0", "id": rid, "result": value}, response=True)

    def error(self, rid, fault):
        error = {"code": fault.code, "message": str(fault)}
        if fault.kind is not None:
            error["data"] = {"kind": fault.kind}
        self.put({"jsonrpc": "2.0", "id": rid, "error": error})

    async def write(self):
        try:
            while True:
                data = await self.queue.get()
                try:
                    async with asyncio.timeout(WRITE_TIMEOUT):
                        pending = memoryview(data)
                        while pending:
                            try:
                                pending = pending[os.write(self.dest, pending):]
                            except BlockingIOError:
                                await ready(self.dest, write=True)
                finally:
                    self.bytes -= len(data)
                    self.queue.task_done()
                await asyncio.sleep(0)
        except (OSError, TimeoutError):
            self.lost.set()


class Server:
    def __init__(self, g, transport):
        self.g, self.io = g, transport
        self.lock = asyncio.Lock()
        self.activation = None
        self.bound = None
        self.events = None
        self.jobs = {}
        self.shutdown = asyncio.Event()
        self.shutdown_id = None
        self.retiring = False

    def active(self, activation_id):
        if self.g.active is None:
            raise Fault("No active session", kind="no_active_session")
        if activation_id != self.activation or self.g.active is not self.bound:
            raise Fault("The session activation has changed", kind="stale_activation")
        return self.g.active

    async def pump(self, active, activation):
        try:
            while not self.io.lost.is_set() and (event := await active.event()) is not None:
                self.io.put({"jsonrpc": "2.0", "method": "session.event",
                             "params": {"activation_id": activation, **asdict(event)}})
                await asyncio.sleep(0)
            self.io.put({"jsonrpc": "2.0", "method": "session.closed",
                         "params": {"session_id": active.info.id, "activation_id": activation}})
        except Exception:
            log.error("RPC event stream failed")
            self.io.lost.set()

    async def drain(self):
        if self.events is not None:
            await self.events
            self.events = None

    async def dispatch(self, method, p):
        g = self.g
        match method:
            case "rpc.info":
                return dict(api_version=1, methods=sorted(METHODS), cwd=g.cwd,
                            limits=dict(frame_bytes=FRAME, pending_requests=PENDING, queue_bytes=QUEUE,
                                        write_timeout_seconds=WRITE_TIMEOUT),
                            constants=dict(EFFORTS=EFFORTS, VIEW_MAX_BYTES=VIEW_MAX_BYTES))
            case "rpc.cancel":
                job = self.jobs.get(p["request_id"])
                return {"requested": bool(job and job[0] == "prompt.submit" and job[1].cancel())}
            case "session.list":
                return [asdict(s) for s in await g.session.list(**p)]
            case "session.new":
                return {"session_id": await g.session.new(**p)}
            case "session.get":
                return snapshot_view(await g.session.get(p["session_id"]))
            case "session.state":
                async with self.lock:
                    self.check_running()
                    if (a := g.active) is None:
                        return None
                    return dict(activation_id=self.activation, info=asdict(a.info), usage=asdict(a.usage),
                                provider=provider_view(a.provider), busy=a.busy, stopping=a.stopping,
                                readiness_error=a.check_ready())
            case "provider.list":
                return [provider_view(p) for p in g.provider.list()]
            case "provider.get":
                return provider_view(g.provider.get(p["name"]))
            case "provider.save":
                return g.provider.save(provider_input(p["provider"], g.provider))
            case "provider.delete":
                return g.provider.delete(p["name"])
            case "provider.models":
                if "provider" in p:
                    provider = provider_input(p["provider"])
                elif (provider := g.provider.get(p["name"])) is None:
                    raise Fault("Provider not found", kind="provider_not_found")
                return await g.provider.models(provider)
            case "turn.stop":
                return self.active(p["activation_id"]).stop()
            case "prompt.submit":
                async with self.lock:
                    self.check_running()
                    self.active(p["activation_id"])
                # There is no suspension between releasing the lock and Giorlib
                # capturing the active session; only receipt waiting suspends.
                return {"message_id": await g.prompt(p["text"])}
        raise AssertionError(method)

    def check_running(self):
        if self.retiring:
            raise Fault("Server is shutting down", kind="shutting_down")

    async def mutate(self, rid, method, p):
        async with self.lock:
            self.check_running()
            if method == "session.start":
                previous = self.g.active
                if previous is not None and previous.busy:
                    raise Fault("A turn is running", kind="session_busy")
                active = await self.g.start(p["session_id"], reason=p.get("reason"))
                if active is not previous:
                    await self.drain()
                    self.activation = uuid4().hex
                    self.bound = active
                self.io.result(rid, dict(session_id=active.info.id, activation_id=self.activation))
                if active is not previous:
                    self.events = asyncio.create_task(self.pump(active, self.activation))
                return
            active = self.active(p["activation_id"])
            match method:
                case "session.close":
                    await active.close()
                    await self.drain()
                    self.activation = self.bound = None
                case _ if active.busy:
                    raise Fault("A turn is running", kind="session_busy")
                case "session.set_provider":
                    if p["name"] is not None and self.g.provider.get(p["name"]) is None:
                        raise Fault("Provider not found", kind="provider_not_found")
                    await active.set_provider(p["name"])
                case "session.set_model":
                    active.set_model(p["model"])
                case "session.set_effort":
                    active.set_effort(p["effort"])
                case "session.rename":
                    active.rename(p["title"])
            self.io.result(rid, None)

    async def request(self, rid, method, p):
        try:
            self.check_running()
            if method in {"session.start", "session.close", "session.rename", "session.set_provider",
                          "session.set_model", "session.set_effort"}:
                await self.mutate(rid, method, p)
            else:
                self.io.result(rid, await self.dispatch(method, p))
        except Fault as exc:
            self.io.error(rid, exc)
        except asyncio.CancelledError:
            self.io.error(rid, Fault("Request cancelled", kind="request_cancelled"))
        except PromptNotAccepted:
            self.io.error(rid, Fault("Prompt was not accepted", kind="prompt_not_accepted"))
        except KeyError:
            self.io.error(rid, Fault("Session not found", kind="session_not_found"))
        except (FileNotFoundError, NotADirectoryError, ValueError):
            self.io.error(rid, invalid_params())
        except Exception as exc:
            # Upstream provider exceptions can include credentials or request headers.
            log.error("RPC method %s failed (%s)", method, type(exc).__name__)
            self.io.error(rid, Fault("Internal error", code=-32603))
        finally:
            self.jobs.pop(rid, None)

    async def read(self):
        def bad_constant(value):
            raise ValueError(value)

        async for frame in self.io.frames():
            try:
                packet = json.loads(frame.decode("utf-8"), parse_constant=bad_constant) if frame is not None else None
            except (ValueError, RecursionError):
                self.io.error(None, Fault("Parse error", code=-32700))
                continue
            if frame is None:
                self.io.error(None, Fault("Frame exceeds input limit", code=-32600))
                continue
            if not isinstance(packet, dict) or packet.get("jsonrpc") != "2.0" or not isinstance(packet.get("method"), str):
                self.io.error(None, Fault("Invalid request", code=-32600))
                continue
            if "id" not in packet:
                continue
            rid, method = packet["id"], packet["method"]
            if not valid_id(rid) or rid in self.jobs:
                self.io.error(None, Fault("Invalid or duplicate request id", code=-32600))
                continue
            if method not in METHODS:
                self.io.error(rid, Fault("Method not found", code=-32601))
                continue
            params = packet.get("params", {})
            try:
                validate(method, params)
            except Fault as exc:
                self.io.error(rid, exc)
                continue
            if method == "rpc.shutdown":
                self.shutdown_id = rid
                self.shutdown.set()
                return
            if method in CONTROL:
                await self.request(rid, method, params)
            elif len(self.jobs) >= PENDING:
                self.io.error(rid, Fault("Too many pending requests", kind="server_busy"))
            else:
                self.jobs[rid] = method, asyncio.create_task(self.request(rid, method, params))
            await asyncio.sleep(0)


async def serve(runtime, source, dest):
    io = Transport(source, dest)
    shutdown = Shutdown()
    runtime._skip_grace = shutdown.repeated
    writer = asyncio.create_task(io.write())
    server = None
    ack_queued = False
    try:
        with shutdown.signals(io.lost.set):
            g = await runtime.__aenter__()
            try:
                server = Server(g, io)
                reader = asyncio.create_task(server.read())
                lost = asyncio.create_task(io.lost.wait())
                try:
                    await asyncio.wait((reader, lost), return_when=asyncio.FIRST_COMPLETED)
                    if reader.done():
                        reader.result()
                finally:
                    shutdown.begin()
                    server.retiring = True
                    if not server.shutdown.is_set():
                        io.lost.set()
                    reader.cancel()
                    lost.cancel()
                    jobs = [task for _, task in server.jobs.values()]
                    for task in jobs:
                        task.cancel()
                    await asyncio.wait((reader, lost, *jobs), timeout=min(0.25, shutdown.remaining()))
            finally:
                await shutdown.finish(runtime.__aexit__(None, None, None))
            await shutdown.finish(server.drain())
            if server.shutdown.is_set() and not io.lost.is_set():
                io.result(server.shutdown_id, None)
                ack_queued = True
                await shutdown.finish(io.queue.join())
    except (CleanupIncomplete, TimeoutError):
        log.error("Gior shutdown incomplete")
        if server is not None and server.shutdown.is_set() and not io.lost.is_set():
            if not ack_queued:
                io.error(server.shutdown_id, Fault("Gior shutdown incomplete", kind="shutdown_incomplete"))
            # Do not extend the shutdown deadline for a blocked transport.
            if shutdown.remaining():
                try:
                    await shutdown.finish(io.queue.join())
                except CleanupIncomplete:
                    pass
        return 1
    finally:
        writer.cancel()
        await asyncio.wait((writer,), timeout=0)
    return 0


def main(argv, *, default_plugins=()):
    parser = argparse.ArgumentParser(prog="gior rpc", description="Serve JSON-RPC over stdin/stdout.")
    parser.add_argument("--cwd")
    parser.add_argument("--db-path")
    plugins = parser.add_mutually_exclusive_group()
    plugins.add_argument("--plugins-file", type=Path, default=GIOR_HOME / "plugins.toml")
    plugins.add_argument("--no-plugins", action="store_true")
    args = parser.parse_args(argv)
    sys.stdout.flush()
    protocol = os.dup(1)
    try:
        os.dup2(2, 1)
        os.set_blocking(protocol, False)
        if PLUGIN_PACKAGES.is_dir():
            sys.path.append(str(PLUGIN_PACKAGES.resolve()))
        if path := os.environ.get("GIOR_METRICS"):
            configure_metrics(path)
        options = {"db_path": args.db_path} if args.db_path is not None else {}
        runtime = Giorlib(args.cwd, plugins_file=None if args.no_plugins else args.plugins_file,
                          default_plugins=default_plugins, **options)
        return asyncio.run(serve(runtime, sys.stdin.fileno(), protocol))
    except KeyboardInterrupt:
        return 130
    finally:
        os.close(protocol)
