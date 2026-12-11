import asyncio
import json
import re
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import AsyncMock, Mock, patch

from giorlib import Giorlib, Provider

from giorlib.core.types import ToolCall
from giorlib.tools.python import PythonTool
from giortui.activity import CallLine
from giortui.app import AgentApp


def plain(text):
    return re.sub(r"\x1b\[[0-9;]*m", "", text)


class ActivityTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.app = AgentApp.__new__(AgentApp)
        self.app.live = []
        self.app.gap_next = True
        self.app.invalidate = Mock()
        self.app.commit = Mock()
        self.call = ToolCall(id="call", name="python", arguments="{}").to_dict()

    def test_fast_tool_call_shows_milliseconds(self):
        line = CallLine("python")
        with patch("giortui.activity.time") as clock:
            clock.monotonic.side_effect = [10.0, 10.012]
            line.start()
            line.finish(failed=False)
        self.assertIn("12ms", line.render(80))
        self.assertNotIn("0.0s", line.render(80))

    def test_live_tool_status_labels(self):
        line = CallLine("python", thought=5)
        self.assertIn("writing... · thought 5s", plain(line.render(80, now=0)))
        line.start()
        self.assertIn("running: python · thought 5s", plain(line.render(80, now=line.started)))
        line.event("sh", "pytest tests")
        self.assertIn("running: pytest tests · bash, thought 5s", plain(line.render(80, now=line.started)))

    def test_compact_summary_omits_zero_line_counts(self):
        line = CallLine("python", thought=5)
        for edit_delta, write_delta, expected in (
            ((89, 170), (0, 14), "bash, 5 edits (-89/+170), 2 writes (+14), thought 5s"),
            ((5, 0), (0, 0), "bash, 5 edits (-5), 2 writes, thought 5s"),
        ):
            with self.subTest(edit=edit_delta, write=write_delta):
                line.finish(False, {"sh": 1, "edit": 5, "write": 2}, elapsed=0,
                            line_changes={"edit": edit_delta, "write": write_delta})
                self.assertIn(f"✓ {expected}", plain(line.render(100)))

    async def test_thought_uses_only_reasoning_deltas(self):
        await self.app.on_step_start()
        with patch("giortui.app.time") as clock:
            clock.monotonic.side_effect = [8.0, 8.25]
            await self.app.on_reasoning("First")
            await self.app.on_reasoning(" second")
            await self.app.on_reasoning("")
            self.assertEqual(self.app.reasoning, "First second")
            await self.app.on_call_args(0, None)
            self.assertIn("thought 250ms", self.app.call_lines[0].render(80))
            await self.app.on_step_end([self.call])
        self.assertEqual(self.app.reasoning, "")
        self.assertIn("thought 250ms", self.app.queued[0].render(80))

    async def test_step_without_reasoning_has_no_label(self):
        await self.app.on_step_start()
        await self.app.on_reasoning("Previous step")
        await self.app.on_step_start()
        await self.app.on_step_end([self.call])
        self.assertNotIn("thought", self.app.queued[0].render(80))

    async def test_single_delta_and_multiple_calls(self):
        await self.app.on_step_start()
        await self.app.on_reasoning("Only chunk")
        await self.app.on_step_end([self.call, self.call])
        first, second = self.app.queued
        self.assertIn("thought 0ms", first.render(80))
        self.assertNotIn("thought", second.render(80))

    def test_multiple_tool_calls_share_one_step_row(self):
        app = AgentApp(Mock())
        app.scr = Mock(width=80)
        app.scr.render.side_effect = lambda renderable: renderable(app.scr.width)
        app.invalidate = Mock()
        result = {"size": 1024, "failed": False, "exit": 0, "calls": {}, "edit_files": []}

        app.on_tool_start("python")
        app.on_tool_event("grep", "query")
        app.on_tool_event("read", "first.txt")
        app.on_tool_event("sh", "ls")
        app.on_tool_end(result)
        self.assertFalse(app.pending)
        self.assertNotIn("↳", "\n".join(app.live[0].lines(app.scr)))
        app.on_tool_start("python")
        app.on_tool_event("read", "second.txt")
        app.on_tool_end(result)
        app.on_step_committed("completed")
        rows = [plain(row) for row in app.pending if row]
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0].startswith("✓ grep, 2 reads, bash"))
        self.assertTrue(rows[0].endswith("ms · 2 KB"))
        self.assertEqual(len(rows[0]), 80)

    def test_resume_never_expands_calls(self):
        app = AgentApp(Mock())
        app.session = Mock()
        app.invalidate = Mock()

        def call(path):
            line = CallLine("python")
            line.event("read", path)
            line.finish(failed=False)
            return dict(kind="call", gap=False, call=dict(line.snapshot(), functions=[("read", path)]))

        summary = dict(kind="summary", elapsed=1, steps=2, gap=False)
        app.show_resumed_session(SimpleNamespace(transcript=[], activity=[
            (0, call("hidden-first")), (0, call("visible-first")), (0, summary),
            (0, call("hidden-second")), (0, call("visible-second")), (0, summary),
        ]))
        output = plain("\n".join(app.pending))
        self.assertNotIn("hidden-", output)
        self.assertNotIn("↳", output)
        self.assertEqual(output.count("✓ read"), 4)
        self.assertEqual(output.count("0ms"), 4)

    async def test_edit_counts_and_distinct_files_from_worker(self):
        tool = PythonTool()
        with TemporaryDirectory() as directory:
            try:
                a, b = (Path(directory) / name for name in ("a.txt", "b.txt"))
                for path in (a, b):
                    path.write_text("old", encoding="utf-8")
                alias = a.with_name("alias.txt")
                alias.symlink_to(a)
                code = (f"edit({str(a)!r}, 'old', 'new'); "
                        f"edit(old='new', new='final', path={str(alias)!r}); "
                        f"edit({str(b)!r}, 'old', 'new')")
                result = await tool.run(json.dumps({"code": code}), lambda _: None)
                self.assertFalse(result.failed, str(result))
                self.assertEqual(result.calls, {"edit": 3})
                self.assertEqual(result.edit_files, {str(a.resolve()), str(b.resolve())})
                line = CallLine("python", thought=2)
                line.finish(result.failed, result.calls, line_changes=result.line_changes)
                self.assertIn("3 edits (-3/+3), thought 2s", line.render(80))
            finally:
                await tool.close()

    async def test_write_counts_new_and_overwritten_lines_separately_from_edits(self):
        with TemporaryDirectory() as directory:
            tool = PythonTool(directory)
            try:
                code = "write('a', 'old\\nkeep\\n'); edit('a', 'old', 'new'); write('a', 'keep\\nadded\\nmore')"
                result = await tool.run(json.dumps({"code": code}), lambda _: None)
                self.assertFalse(result.failed, str(result))
                self.assertEqual(result.line_changes, {"write": [1, 4], "edit": [1, 1]})
                line = CallLine("python")
                line.finish(False, result.calls, elapsed=0.097, line_changes=result.line_changes)
                row = plain(line.render(80))
                self.assertTrue(row.startswith("✓ 2 writes (-1/+4), edit (-1/+1)"))
                self.assertTrue(row.endswith("97ms · 0 B"))
            finally:
                await tool.close()

    async def test_live_runtime_and_resume_show_the_same_step_row(self):
        with TemporaryDirectory() as directory:
            async with Giorlib(cwd=directory, db_path=":memory:") as g:
                g.provider.save(Provider("test"))
                sid = await g.session.new()
                app = AgentApp(g)
                await app.activate(sid)
                active = app.session
                await active.set_provider("test")
                active.set_model("model")
                calls = [ToolCall(str(i), "python", json.dumps({"code": code})).to_dict()
                         for i, code in enumerate(("write('a', 'old')", "edit('a', 'old', 'new')"))]
                step = AsyncMock(side_effect=[{"role": "assistant", "tool_calls": calls}, None])
                active._agent._get_backend = AsyncMock(return_value=Mock(
                    model="model", effort=None, measure_step=step))
                finished = asyncio.Event()
                render_activity = app.activity_lines

                def observe(data):
                    if data["kind"] == "summary":
                        finished.set()
                    return render_activity(data)

                app.activity_lines = observe
                await g.prompt("show tool summary")
                await asyncio.wait_for(finished.wait(), 5)
                visible = [row for row in app.pending if "✓" in row]
                self.assertEqual(len(visible), 1)
                self.assertIn("write (+1), edit (-1/+1)", visible[0])
                self.assertIn("ms", visible[0])
                snapshot = await g.session.get(sid)
                app.pending.clear()
                app.show_resumed_session(snapshot)
                self.assertEqual([row for row in app.pending if "✓" in row], visible)
                await active.close()
                await app.events_task
