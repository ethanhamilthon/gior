import json
import sqlite3
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import AsyncMock, Mock

from giorlib import Giorlib, Provider
from giorlib.llm.chat import to_chat
from giorlib.llm.responses import to_input
from giorlib.store import Store
from giorlib.store.db import MIGRATIONS
from giorlib.store.history import for_model


class StepHistoryTests(unittest.IsolatedAsyncioTestCase):
    async def test_resume_preserves_input_but_drops_unpaired_calls(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "gior.db"
            store = Store(path)
            store.save_provider(Provider("test"))
            sid = store.create_session("test", "model", cwd=directory).id
            step_id, (mid,) = store.begin_step(sid, "user", "interrupted-turn", ["first"])
            store.add_message(sid, {"role": "assistant", "content": "Checking", "tool_calls": [
                {"id": "orphan", "name": "python", "arguments": "{}"},
            ]}, step_id=step_id)
            store.close()  # Simulate losing the process before it could finish the step.

            async with Giorlib(db_path=path) as g:
                snapshot = await g.session.get(sid)
                self.assertEqual(snapshot.steps[0].status, "interrupted")
                self.assertEqual(snapshot.steps[0].messages[0].id, mid)
                self.assertEqual(snapshot.steps[0].calls[0].payload["call_id"], "orphan")
                active = await g.start(sid)
                self.assertFalse(active.busy)
                backend = Mock(model="model", effort=None, measure_step=AsyncMock(
                    return_value={"role": "assistant", "content": "done"}))
                active._agent._get_backend = AsyncMock(return_value=backend)
                await g.prompt("continue")
                while (await active.event()).kind != "turn.finished":
                    pass
                history = backend.measure_step.await_args.args[0]
                self.assertEqual(history, [
                    {"role": "user", "content": "first"},
                    {"role": "assistant", "content": "Checking"},
                    {"role": "user", "content": "continue"},
                ])

    async def test_v4_migration_keeps_order_activity_usage_and_attachments(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "legacy.db"
            db = sqlite3.connect(path)
            with db:
                db.executescript("\n".join(MIGRATIONS[:4]))
                db.execute("PRAGMA user_version=4")
                db.execute("INSERT INTO sessions (id, short_id, cwd, usage) VALUES (1, 'saved', ?, ?)",
                           (directory, json.dumps({"requests": 2, "input": 100, "context": 80})))
                rows = [
                    {"role": "user", "content": "look"},
                    {"role": "assistant", "content": None, "tool_calls": [
                        {"id": "c1", "name": "python", "arguments": "{}"}],
                     "raw": {"responses": [{"type": "reasoning", "id": "private"}]}},
                    {"role": "tool", "call_id": "c1", "content": "ok", "image_paths": ["photo.png"]},
                ]
                db.executemany("INSERT INTO messages (session_id, data) VALUES (1, ?)",
                               [(json.dumps(row),) for row in rows])
                db.execute("INSERT INTO activity (session_id, after_message, data) VALUES (1, 2, ?)",
                           (json.dumps({"kind": "call", "gap": True}),))
            db.close()
            async with Giorlib(db_path=path) as g:
                snapshot = await g.session.get("saved")
                step, = snapshot.steps
                self.assertEqual(step.type, "legacy")
                self.assertIsNone(step.usage)
                self.assertEqual([m.type for m in step.messages], ["user", "agent", "call", "output", "image"])
                self.assertEqual(snapshot.activity, [(2, {"kind": "call", "gap": True})])
                self.assertEqual((snapshot.usage.requests, snapshot.usage.input, snapshot.usage.context), (2, 100, 80))
                self.assertNotIn("raw", snapshot.transcript[1])
                self.assertEqual(snapshot.transcript[-1]["image_paths"], ["photo.png"])
                ids = [m.id for m in step.messages]
            async with Giorlib(db_path=path) as g:
                self.assertEqual([m.id for m in (await g.session.get("saved")).steps[0].messages], ids)

    def test_adapters_use_same_records_and_private_data_only_at_origin(self):
        origin = ["same", "model", "responses", None]
        store = Store(":memory:")
        self.addCleanup(store.close)
        sid = store.create_session().id
        step_id, _ = store.begin_step(sid, "user", "turn", ["first"])
        store.add_message(sid, {"role": "assistant", "content": None, "tool_calls": [
            {"id": "c1", "name": "python", "arguments": "{}"},
        ], "raw": {"responses": [{"type": "reasoning", "id": "private"}, {
            "type": "function_call", "call_id": "c1", "name": "python", "arguments": "{}",
        }]}, "_origin": origin}, step_id=step_id)
        store.add_message(sid, {"role": "tool", "call_id": "c1", "content": "ok"}, step_id=step_id)
        rows = store.messages(sid)
        responses = to_input(for_model(rows, origin))
        chat = to_chat("system", for_model(rows, ["other", "model", "chat", None]))
        self.assertEqual(responses[1]["id"], "private")
        self.assertEqual(responses[-1]["call_id"], "c1")
        self.assertEqual(chat[-1], {"role": "tool", "tool_call_id": "c1", "content": "ok"})
        self.assertNotIn("private", repr(chat))
