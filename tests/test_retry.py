from types import SimpleNamespace as NS
import unittest
from unittest.mock import AsyncMock, patch

import httpx2 as httpx
from openai import APIStatusError

from giorlib.llm.chat import ChatBackend
from giorlib.llm.responses import ResponsesBackend
from giorlib.metrics import StepMetrics


def status(code, body=None, delay=None):
    response = httpx.Response(code, request=httpx.Request("POST", "https://example.invalid"),
                              headers={} if delay is None else {"Retry-After": str(delay)})
    return APIStatusError("provider status", response=response, body=body)


class Stream:
    def __init__(self, *events):
        self.events = iter(events)
        self.close = AsyncMock()

    def __aiter__(self):
        return self

    async def __anext__(self):
        ev = next(self.events, None)
        if ev is None:
            raise StopAsyncIteration
        if isinstance(ev, Exception):
            raise ev
        return ev


class Sink:
    stop_requested = False

    def __init__(self):
        self.on_reasoning = AsyncMock()
        self.on_text = AsyncMock()
        self.on_call_args = AsyncMock()
        self.retries = []

    def on_retry(self, *args):
        self.retries.append(args)


def backend(cls, *attempts):
    create = AsyncMock(side_effect=attempts)
    client = NS(chat=NS(completions=NS(create=create)), responses=NS(create=create))
    return cls(client, "model", None, "test", []), create


def events(cls):
    if cls is ChatBackend:
        return NS(choices=[NS(delta=NS(content="hello", tool_calls=[]), finish_reason="stop")]),
    return (NS(type="response.output_text.delta", delta="hello"),
            NS(type="response.completed", response=NS(output=[])))


class RetryTests(unittest.IsolatedAsyncioTestCase):
    async def test_retry_after_disconnect_closes_stream_before_next_attempt(self):
        for cls in (ChatBackend, ResponsesBackend):
            with self.subTest(cls=cls):
                dead, ok = Stream(ConnectionError()), Stream(*events(cls))
                model, create = backend(cls, dead, status(429, delay=3), ok)
                sink = Sink()

                async def wait(delay):
                    self.assertEqual(dead.close.await_count, 1)

                with patch("giorlib.llm.base.asyncio.sleep", side_effect=wait) as sleep:
                    result = await model.measure_step([], sink, StepMetrics())
                self.assertEqual(result["content"], "hello")
                self.assertEqual(create.await_count, 3)
                self.assertEqual(sleep.await_args.args, (3,))
                self.assertEqual(sink.retries[-1], (3, 3, 3))
                ok.close.assert_awaited_once()

    async def test_permanent_or_visible_failures_do_not_retry(self):
        for cls in (ChatBackend, ResponsesBackend):
            for failure in (status(401), status(429, {"code": "insufficient_quota"}), status(503, delay=31),
                            Stream(events(cls)[0], ConnectionError())):
                with self.subTest(cls=cls, failure=failure):
                    model, create = backend(cls, failure)
                    with self.assertRaises((APIStatusError, ConnectionError)):
                        await model.measure_step([], Sink(), StepMetrics())
                    create.assert_awaited_once()

    async def test_chat_stream_options_fallback_shares_attempt_budget(self):
        model, create = backend(ChatBackend, status(400, {"param": "stream_options"}), status(503), status(503))
        with patch("giorlib.llm.base.asyncio.sleep", new_callable=AsyncMock):
            with self.assertRaises(APIStatusError):
                await model.measure_step([], Sink(), StepMetrics())
        self.assertEqual(create.await_count, 3)
        self.assertIn("stream_options", create.await_args_list[0].kwargs)
        self.assertNotIn("stream_options", create.await_args_list[1].kwargs)

    async def test_retry_does_not_duplicate_input_or_execute_partial_call(self):
        import asyncio
        from giorlib import Giorlib, Provider

        for cls in (ChatBackend, ResponsesBackend):
            for complete in (False, True):
                with self.subTest(cls=cls, complete=complete):
                    if cls is ChatBackend:
                        call = NS(id="py", index=0, function=NS(name="python", arguments='{"code":"1"}'))
                        begin = NS(choices=[NS(delta=NS(content=None, tool_calls=[call]),
                                               finish_reason="tool_calls" if complete else None)])
                        tool_events = [begin] if complete else [begin, ConnectionError("truncated")]
                    else:
                        item = NS(type="function_call", name="python", call_id="py", arguments='{"code":"1"}',
                                  model_dump=lambda **_: {"type": "function_call", "name": "python",
                                                         "call_id": "py", "arguments": '{"code":"1"}'})
                        begin = NS(type="response.output_item.added", item=item, output_index=0)
                        finish = NS(type="response.completed", response=NS(output=[item]))
                        tool_events = [begin, finish if complete else ConnectionError("truncated")]
                    model, create = backend(cls, status(503), Stream(*tool_events), Stream(*events(cls)))
                    async with Giorlib(db_path=":memory:") as g:
                        g.provider.save(Provider("test"))
                        sid = await g.session.new()
                        active = await g.start(sid)
                        await active.set_provider("test")
                        active.set_model("model")
                        active._agent._get_backend = AsyncMock(return_value=model)
                        tool = active._agent.tools["python"]
                        with patch.object(tool, "run", new=AsyncMock(return_value="one result")) as run, \
                                patch("giorlib.llm.base.asyncio.sleep", new_callable=AsyncMock):
                            await g.prompt("run once")
                            async with asyncio.timeout(3):
                                while (final := await active.event()).kind != "turn.finished":
                                    pass
                            self.assertEqual(run.await_count, int(complete))
                        saved = await g.session.get(sid)
                        self.assertEqual([m["content"] for m in saved.transcript if m["role"] == "user"],
                                         ["run once"])
                        self.assertEqual(create.await_count, 2 + int(complete))
                        self.assertEqual(final.data["steps"], 1 + int(complete))
                        self.assertEqual(final.data["status"], "completed" if complete else "failed")
