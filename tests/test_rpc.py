import asyncio
import json
from pathlib import Path
import signal
import sys
from tempfile import TemporaryDirectory
import unittest


class Client:
    def __init__(self, proc):
        self.p = proc
        self.next_id = 0
        self.inbox = []

    async def send(self, method, **params):
        self.next_id += 1
        await self.raw(json.dumps(dict(jsonrpc="2.0", id=self.next_id, method=method, params=params)))
        return self.next_id

    async def raw(self, line):
        self.p.stdin.write(line.encode() + b"\n")
        await self.p.stdin.drain()

    async def take(self, predicate):
        async with asyncio.timeout(10):
            while True:
                for i, m in enumerate(self.inbox):
                    if predicate(m):
                        return self.inbox.pop(i)
                line = await self.p.stdout.readline()
                if not line:
                    raise AssertionError("unexpected RPC EOF")
                self.inbox.append(json.loads(line))

    async def response(self, rid):
        return await self.take(lambda m: m.get("id", object()) == rid)

    async def call(self, method, **params):
        m = await self.response(await self.send(method, **params))
        if "error" in m:
            raise AssertionError(m)
        return m["result"]

    async def event(self, kind):
        return (await self.take(lambda m: m.get("method") == "session.event" and m["params"]["kind"] == kind))["params"]


class RPCTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    async def start(self, *args):
        proc = await asyncio.create_subprocess_exec(
            sys.executable, "-m", "giortui", "rpc", "--db-path", str(self.root / "test.db"),
            "--cwd", str(self.root), *(args or ("--no-plugins",)),
            stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE)
        self.addAsyncCleanup(self.reap, proc)
        return Client(proc)

    async def reap(self, proc):
        if proc.returncode is None:
            proc.kill()
        await proc.communicate()

    async def test_protocol_lifecycle_and_provider_secrets(self):
        c = await self.start()
        await c.raw("{")
        self.assertEqual((await c.response(None))["error"]["code"], -32700)
        self.assertEqual((await c.call("rpc.info"))["api_version"], 1)
        self.assertIsNone(await c.call("session.state"))
        unknown = await c.response(await c.send("unknown"))
        self.assertEqual(unknown["error"]["code"], -32601)
        await c.call("provider.save", provider={"name": "test", "key": "$MY_KEY", "headers": {"X-Test": "secret"}})
        await c.call("provider.save", provider={"name": "test", "base": "http://localhost"})
        p = await c.call("provider.get", name="test")
        self.assertEqual(p["key_ref"], "$MY_KEY")
        self.assertEqual(p["headers"], ["X-Test"])
        self.assertNotIn("secret", json.dumps(p))
        session = (await c.call("session.new"))["session_id"]
        first = await c.call("session.start", session_id=session)
        self.assertEqual(first, await c.call("session.start", session_id=session))
        aid = {"activation_id": first["activation_id"]}
        await c.call("session.set_provider", **aid, name="test")
        await c.call("session.set_model", **aid, model="local")
        await c.call("session.set_effort", **aid, effort="low")
        await c.call("session.rename", **aid, title="RPC demo")
        self.assertEqual((await c.call("session.get", session_id=session))["info"]["title"], "RPC demo")
        other = (await c.call("session.new", inherit=session))["session_id"]
        second = await c.call("session.start", session_id=other, reason="new")
        self.assertNotEqual(first["activation_id"], second["activation_id"])
        self.assertEqual(c.inbox.pop(0)["method"], "session.closed")
        stale = await c.response(await c.send("session.rename", **aid, title="ignored"))
        self.assertEqual(stale["error"]["data"]["kind"], "stale_activation")
        self.assertEqual((await c.call("session.state"))["info"]["model"], "local")
        self.assertEqual(len(await c.call("session.list", limit=None)), 2)
        await c.call("rpc.shutdown")
        self.assertEqual(c.inbox.pop(0)["method"], "session.closed")
        self.assertEqual(await asyncio.wait_for(c.p.wait(), 5), 0)

    async def test_signal_and_eof(self):
        for termination in ("signal", "eof"):
            c = await self.start()
            sid = (await c.call("session.new"))["session_id"]
            await c.call("session.start", session_id=sid)
            if termination == "signal":
                c.p.send_signal(signal.SIGTERM)
            else:
                c.p.stdin.close()
            self.assertEqual(await asyncio.wait_for(c.p.wait(), 5), 0)

    async def test_stream_tools_steering_stop_and_resume(self):
        release = asyncio.Event()
        second_step = asyncio.Event()
        finish = asyncio.Event()
        calls = []
        connections = set()

        async def provider(reader, writer):
            connections.add(writer)
            try:
                head = await reader.readuntil(b"\r\n\r\n")
                headers = dict(line.split(b": ", 1) for line in head.lower().split(b"\r\n") if b": " in line)
                req = json.loads(await reader.readexactly(int(headers.get(b"content-length", b"0"))) or b"{}")
                if head.startswith(b"GET "):
                    body = b'{"object":"list","data":[{"id":"test","object":"model","created":0,"owned_by":"local"}]}'
                    writer.write(b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n"
                                 + f"Content-Length: {len(body)}\r\n\r\n".encode() + body)
                    await writer.drain()
                    return
                calls.append(req)
                writer.write(b"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n")

                async def chunk(delta=None, finish_reason=None, usage=None):
                    choices = [] if delta is None else [dict(index=0, delta=delta, finish_reason=finish_reason)]
                    event = dict(id="stub", created=0, model="test", object="chat.completion.chunk", choices=choices)
                    if usage:
                        event["usage"] = usage
                    writer.write(b"data: " + json.dumps(event).encode() + b"\n\n")
                    await writer.drain()

                if len(calls) == 1:
                    await chunk({"reasoning_content": "thinking"})
                    await release.wait()
                    await chunk({"tool_calls": [{"index": 0, "id": "tool1", "type": "function", "function": {
                        "name": "python", "arguments": json.dumps({"code": "1 + 1"})}}]}, "tool_calls")
                    await chunk(usage=dict(prompt_tokens=7, completion_tokens=5, total_tokens=12))
                    writer.write(b"data: [DONE]\n\n")
                    await writer.drain()
                else:
                    await chunk({"content": "hello"})
                    second_step.set()
                    await finish.wait()
            except (asyncio.IncompleteReadError, ConnectionError):
                pass
            finally:
                writer.close()
                connections.discard(writer)

        listener = await asyncio.start_server(provider, "127.0.0.1", 0)
        self.addAsyncCleanup(listener.wait_closed)
        self.addCleanup(listener.close)
        self.addCleanup(finish.set)
        self.addCleanup(release.set)
        self.addCleanup(lambda: [w.close() for w in connections])
        port = listener.sockets[0].getsockname()[1]
        c = await self.start()
        await c.call("provider.save", provider={"name": "stub", "base": f"http://127.0.0.1:{port}/v1", "key": "test"})
        self.assertEqual(await c.call("provider.models", name="stub"), ["test"])
        sid = (await c.call("session.new"))["session_id"]
        aid = {"activation_id": (await c.call("session.start", session_id=sid))["activation_id"]}
        await c.call("session.set_provider", **aid, name="stub")
        await c.call("session.set_model", **aid, model="test")
        await c.call("session.rename", **aid, title="Turn history")
        first = await c.call("prompt.submit", **aid, text="run a tool")
        self.assertEqual((await c.event("user.message"))["data"]["message_id"], first["message_id"])
        self.assertEqual((await c.event("reasoning.delta"))["data"]["text"], "thinking")
        cancelled = await c.send("prompt.submit", **aid, text="cancel me")
        self.assertTrue((await c.call("rpc.cancel", request_id=cancelled))["requested"])
        self.assertEqual((await c.response(cancelled))["error"]["data"]["kind"], "request_cancelled")
        steering = await c.send("prompt.submit", **aid, text="keep going")
        release.set()
        output = await c.event("call.finished")
        self.assertFalse(output["data"]["failed"], output)
        self.assertIn("result", await c.response(steering))
        self.assertEqual((await c.event("usage.updated"))["data"]["usage"]["input"], 7)
        self.assertEqual((await c.event("agent.delta"))["data"]["text"], "hello")
        self.assertTrue(second_step.is_set())
        pending = await c.send("prompt.submit", **aid, text="too late")
        await c.call("turn.stop", **aid)
        self.assertEqual((await c.event("turn.finished"))["data"]["status"], "stopped")
        self.assertEqual((await c.response(pending))["error"]["data"]["kind"], "prompt_not_accepted")
        finish.set()
        await c.call("rpc.shutdown")
        await c.p.wait()
        second = await self.start()
        snapshot = await second.call("session.get", session_id=sid)
        self.assertEqual(snapshot["info"]["title"], "Turn history")
        self.assertEqual([m["content"] for m in snapshot["transcript"] if m["role"] == "user"],
                         ["run a tool", "keep going"])
        self.assertTrue(snapshot["activity"])
        await second.call("rpc.shutdown")
        listener.close()

    async def test_plugin_stdout_never_reaches_protocol(self):
        package = self.root / "plugin-packages"
        info = package / "noise-1.0.dist-info"
        info.mkdir(parents=True)
        (info / "entry_points.txt").write_text("[gior.plugins]\nnoise = noise\n")
        (package / "noise.py").write_text(
            'print("loading plugin")\n'
            'from giorlib.plugins.api import on\n'
            '@on("app.quit")\n'
            'async def quit(config, event):\n'
            '    print("closing plugin")\n')
        options = self.root / "plugins.toml"
        options.write_text("[plugins.noise]\nenabled = true\n")
        from unittest.mock import patch
        with patch.dict("os.environ", {"GIOR_HOME": str(self.root)}):
            c = await self.start("--plugins-file", str(options))
        await c.call("rpc.info")
        await c.call("rpc.shutdown")
        err = await asyncio.wait_for(c.p.stderr.read(), 5)
        self.assertIn(b"loading plugin", err)
        self.assertIn(b"closing plugin", err)

    async def test_unread_stdout_and_broken_pipe_do_not_prevent_exit(self):
        for broken in (False, True):
            proc = await asyncio.create_subprocess_exec(
                sys.executable, "-m", "giortui", "rpc", "--db-path", ":memory:", "--no-plugins",
                stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE)
            self.addAsyncCleanup(self.reap, proc)
            # Stop the local pipe reader so the server must handle either EPIPE or backpressure.
            stdout = proc._transport.get_pipe_transport(1)
            if broken:
                stdout.close()
            else:
                stdout.pause_reading()
            record = json.dumps(dict(jsonrpc="2.0", id="x" * (512 * 1024), method="rpc.info")).encode() + b"\n"
            proc.stdin.write(record)
            try:
                await proc.stdin.drain()
                async with asyncio.timeout(9):
                    while proc.returncode is None:
                        await asyncio.sleep(0.05)
            finally:
                stdout.close()
            self.assertEqual(await proc.wait(), 0)
