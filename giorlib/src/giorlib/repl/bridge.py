"""Bounded JSON calls between a REPL worker and its owning runtime."""
from __future__ import annotations

import asyncio
import json
import math
import os
import socket
import struct
import threading

MAX_FRAME = 1024 * 1024
CALL_TIMEOUT = 30.0
HEADER = struct.Struct("!I")


class PluginFunctionError(RuntimeError):
    """A registered REPL function could not complete."""


def _validate(value, depth=0):
    if depth > 64:
        raise ValueError("JSON nesting limit")
    kind = type(value)
    if value is None or kind in (bool, int, str) or (kind is float and math.isfinite(value)):
        return
    if kind is list:
        for item in value:
            _validate(item, depth + 1)
    elif kind is dict and all(type(key) is str for key in value):
        for item in value.values():
            _validate(item, depth + 1)
    else:
        raise ValueError("not a JSON value")


def _frame(value):
    _validate(value)
    body = json.dumps(value, ensure_ascii=True, allow_nan=False, separators=(",", ":")).encode()
    if len(body) > MAX_FRAME:
        raise ValueError("frame too large")
    return HEADER.pack(len(body)) + body


def _length(header):
    size, = HEADER.unpack(header)
    if not 0 < size <= MAX_FRAME:
        raise ValueError("invalid frame length")
    return size


def _decode(body):
    value = json.loads(body)
    _validate(value)
    return value


_BAD_DATA = (ValueError, TypeError, OverflowError, RecursionError)
_BAD_FRAME = (OSError, EOFError) + _BAD_DATA


class WorkerBridge:
    def __init__(self, sock: socket.socket):
        self.sock = sock
        self.thread = threading.get_ident()
        self.pid = os.getpid()
        self.run_id = None
        self.seq = 0

    def _read(self, size):
        data = bytearray()
        while len(data) < size:
            chunk = self.sock.recv(size - len(data))
            if not chunk:
                raise EOFError
            data.extend(chunk)
        return data

    def wrapper(self, name):
        def call(*args, **kwargs):
            if self.run_id is None or os.getpid() != self.pid or threading.get_ident() != self.thread:
                raise PluginFunctionError(f"{name}: REPL execution thread required")
            self.seq += 1
            request_id = self.seq
            try:
                frame = _frame([self.run_id, request_id, name, list(args), kwargs])
            except _BAD_DATA:
                raise PluginFunctionError(f"{name}: invalid arguments or request too large") from None
            try:
                self.sock.sendall(frame)
                reply_id, ok, result = _decode(self._read(_length(self._read(HEADER.size))))
                if reply_id != request_id or type(ok) is not bool:
                    raise ValueError
            except _BAD_FRAME:
                raise PluginFunctionError(f"{name}: transport failure") from None
            if not ok:
                raise PluginFunctionError(f"{name}: {result}")
            return result

        call.__name__ = name
        return call


class HostBridge:
    def __init__(self, sock, callbacks, proc):
        self.sock = sock
        self.sock.setblocking(False)
        self.callbacks = callbacks
        self.proc = proc
        self.run_id = None
        self.call = None
        self.task = asyncio.create_task(self._serve())

    def end(self):
        self.run_id = None
        if self.call is not None:
            self.call.cancel()

    def close(self):
        self.end()
        self.task.cancel()
        self.sock.close()

    async def _read(self, size):
        loop = asyncio.get_running_loop()
        data = bytearray()
        while len(data) < size:
            chunk = await loop.sock_recv(self.sock, size - len(data))
            if not chunk:
                raise EOFError
            data.extend(chunk)
        return data

    @staticmethod
    def _discard(task):
        if not task.cancelled():
            task.exception()

    async def _invoke(self, fn, args, kwargs, exited, run_id):
        async def invoke():
            return await fn(*args, **kwargs)

        self.call = task = asyncio.create_task(invoke())
        task.add_done_callback(self._discard)
        try:
            done, _ = await asyncio.wait((task, exited), timeout=CALL_TIMEOUT, return_when=asyncio.FIRST_COMPLETED)
            if exited in done or self.run_id != run_id:
                raise EOFError
            if task not in done:
                return False, "timed out"
            if task.cancelled() or task.exception() is not None:
                return False, "callback failed"
            return True, task.result()
        finally:
            if not task.done():
                task.cancel()
            self.call = None

    async def _serve(self):
        exited = asyncio.create_task(self.proc.wait())
        last_id = 0
        try:
            while True:
                size = _length(await self._read(HEADER.size))
                run_id, rid, name, args, kwargs = _decode(await self._read(size))
                if (self.run_id is None or run_id != self.run_id or type(rid) is not int or rid <= last_id
                        or not isinstance(name, str) or type(args) is not list or type(kwargs) is not dict):
                    break
                last_id = rid
                if (fn := self.callbacks.get(name)) is None:
                    ok, result = False, "unknown function"
                else:
                    ok, result = await self._invoke(fn, args, kwargs, exited, run_id)
                try:
                    frame = _frame([rid, ok, result])
                except _BAD_DATA:
                    frame = _frame([rid, False, "invalid result or reply too large"])
                await asyncio.get_running_loop().sock_sendall(self.sock, frame)
        except _BAD_FRAME:
            pass
        finally:
            exited.cancel()
            self.sock.close()
