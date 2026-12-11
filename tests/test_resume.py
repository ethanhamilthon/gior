import asyncio
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import AsyncMock, Mock, patch

from giorlib import Giorlib, Provider
from giorlib.tools.base import ToolResult
from giortui.app import AgentApp
from giortui.commands import COMMANDS, MENU


class ResumeTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.g = await self.enterAsyncContext(Giorlib(db_path=":memory:"))
        self.store = self.g._store  # arrange fixture data only
        self.app = AgentApp(self.g)
        self.initial = await self.g.session.new()
        await self.app.activate(self.initial)
        self.addAsyncCleanup(self.cleanup_app)
        self.g.provider.save(Provider("saved"))
        self.saved = self.store.create_session("saved", "test-model", "high")
        self.messages = [
            {"role": "user", "content": "Earlier question"},
            {"role": "assistant", "content": "Earlier answer"},
            {"role": "tool", "call_id": "test", "content": "Hidden tool output"},
        ]
        for message in self.messages:
            self.store.add_message(self.saved.id, message)
        self.resume = COMMANDS["/resume"]

    async def cleanup_app(self):
        await self.app.session.close()
        await self.app.events_task

    async def test_picker_selection_restores_settings_and_history(self):
        previous = self.app.session
        client = Mock(close=AsyncMock())
        previous._agent._client = client
        self.app.pick = AsyncMock(return_value=self.saved.id)
        await self.resume(self.app, [])
        self.assertEqual(self.app.session.info.id, self.saved.id)
        self.assertEqual(self.app.session.info.provider, "saved")
        self.assertEqual(self.app.session.info.model, "test-model")
        self.assertEqual(self.app.session.info.effort, "high")
        snapshot = await self.g.session.get(self.saved.id)
        self.assertEqual([{k: v for k, v in m.items() if k != "message_id"} for m in snapshot.transcript],
                         self.messages)
        self.assertIsNone(await previous.event())
        client.close.assert_awaited_once()
        transcript = "\n".join(self.app.pending)
        self.assertIn("Earlier question", transcript)
        self.assertIn("Earlier answer", transcript)
        self.assertNotIn("Hidden tool output", transcript)

    async def test_picker_only_shows_nonempty_sessions_in_this_directory(self):
        self.store.add_message(self.initial, {"role": "user", "content": "Current"})
        with TemporaryDirectory() as other_cwd:
            other = await self.g.session.new(other_cwd)
            self.store.add_message(other, {"role": "user", "content": "Other directory"})
        for _ in range(21):
            await self.g.session.new()
        self.app.pick = AsyncMock(return_value=None)
        await self.resume(self.app, [])
        self.assertTrue(any(item.value == "/resume" for item in MENU))
        items = self.app.pick.await_args.args[1]
        self.assertEqual([item.value for item in items], [self.saved.id])
        self.assertIn(self.saved.id, items[0].label)
        self.assertEqual(self.app.session.info.id, self.initial)

    async def test_resume_does_not_take_an_id_argument(self):
        self.app.error = AsyncMock()
        self.app.pick = AsyncMock()
        await self.resume(self.app, [self.saved.id])
        self.app.error.assert_awaited_once_with("Usage: /resume")
        self.app.pick.assert_not_awaited()
        self.assertEqual(self.app.session.info.id, self.initial)


class ResumePersistenceTests(unittest.IsolatedAsyncioTestCase):
    async def test_turn_usage_and_execution_replay_after_reopening_database(self):
        async def step(history, agent, metrics):
            metrics.input_tokens, metrics.output_tokens, metrics.cached_tokens = 80, 20, 40
            if history[-1]["role"] == "user":
                await agent.on_call_args(0, "python", "{}")
                return {"role": "assistant", "content": None, "tool_calls": [
                    {"id": "call", "name": "python", "arguments": "{}"},
                ]}
            await agent.on_text("Final answer")
            return {"role": "assistant", "content": "Final answer"}

        with TemporaryDirectory() as directory:
            path = Path(directory) / "sessions.db"
            async with Giorlib(db_path=path) as g:
                g.provider.save(Provider("saved"))
                sid = await g.session.new()
                t = await g.start(sid)
                await t.set_provider("saved")
                t.set_model("test-model")
                mock_run = AsyncMock(return_value=ToolResult(
                    "x" * 3072, calls={"edit": 7}, exit=1, failed=True, edit_files={"a", "b"},
                ))
                backend = Mock(model="test-model", effort=None, measure_step=step)
                t._agent._get_backend = AsyncMock(return_value=backend)
                with patch.object(t._agent.tools["python"], "run", mock_run), \
                        patch("giorlib.runtime.monotonic", side_effect=[10.0, 10.0, 10.012, 89.0]):
                    mid = await g.prompt("Initial question")
                    async with asyncio.timeout(5):
                        while (await t.event()).kind != "turn.finished":
                            pass

            async with Giorlib(db_path=path) as g:
                app = AgentApp(g)
                await app.activate(await g.session.new())
                self.assertEqual(app.session.usage.requests, 0)
                app.pick = AsyncMock(return_value=sid)
                await COMMANDS["/resume"](app, [])
                usage = app.session.usage
                self.assertEqual((usage.requests, usage.input, usage.output, usage.context), (2, 160, 40, 100))
                self.assertEqual(usage.cache_ratio, 0.5)
                transcript = "\n".join(app.pending)
                markers = ("Initial question", "7 edits", "exit 1", "12ms", "3 KB",
                           "Final answer", "1m 19s", "2 steps")
                offsets = [transcript.index(marker) for marker in markers]
                self.assertEqual(offsets, sorted(offsets))
                snapshot = await g.session.get(sid)
                self.assertEqual(len(snapshot.activity), 2)
                self.assertEqual([step.type for step in snapshot.steps], ["user", "output"])
                first, second = snapshot.steps
                self.assertEqual([m.type for m in first.messages], ["user", "agent", "call", "output"])
                self.assertEqual(first.messages[0].id, mid)
                self.assertEqual(first.calls[0].payload["call_id"], first.outputs[0].payload["call_id"])
                self.assertEqual(second.usage.input_tokens, 80)
                self.assertEqual(second.activities[-1].payload["status"], "completed")
                self.assertEqual([m["role"] for m in snapshot.transcript],
                                 ["user", "assistant", "tool", "assistant"])
                await COMMANDS["/new"](app, [])
                self.assertEqual(app.session.usage.requests, 0)
                self.assertEqual((await g.session.get(sid)).usage.requests, 2)
                await app.session.close()
                await app.events_task
