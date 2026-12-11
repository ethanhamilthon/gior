import asyncio
import json
import os
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import AsyncMock, Mock, patch

from giorlib import Giorlib, PromptNotAccepted, Provider, UserMessage
from giorlib.llm.base import Backend


class RuntimeTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        directory = self.enterContext(TemporaryDirectory())
        self.directory = Path(directory).resolve()
        self.g = await self.enterAsyncContext(Giorlib(cwd=self.directory, db_path=":memory:"))
        self.sid = await self.g.session.new()
        self.g.provider.save(Provider("test"))
        self.t = await self.g.start(self.sid)
        await self.t.set_provider("test")
        self.t.set_model("mock-model")

    def backend(self, step):
        self.t._agent._get_backend = AsyncMock(return_value=Mock(
            model="mock-model", effort=None, measure_step=step,
        ))

    async def events(self):
        async with asyncio.timeout(5):
            events = []
            while event := await self.t.event():
                events.append(event)
                if event.kind == "turn.finished":
                    return events
        self.fail("Event stream closed without turn.finished")

    async def test_prompt_and_steering_share_turn_and_stream(self):
        entered, proceed = asyncio.Event(), asyncio.Event()
        steps = []

        async def step(history, agent, metrics):
            steps.append(history[-1]["content"])
            if len(steps) == 1:
                entered.set()
                await proceed.wait()
            for chunk in ["mock", " answer"]:
                await agent.on_text(chunk)
            return {"role": "assistant", "content": "mock answer"}

        self.backend(step)
        listener = asyncio.create_task(self.events())
        first = asyncio.create_task(self.g.prompt(UserMessage("first")))
        await entered.wait()
        first_id = await asyncio.wait_for(first, 1)
        self.assertTrue(self.t.busy)
        second = asyncio.create_task(self.g.prompt("second"))
        third = asyncio.create_task(self.g.prompt("third"))
        await asyncio.sleep(0)
        self.assertFalse(second.done())
        proceed.set()
        ids = [first_id, *await asyncio.gather(second, third)]
        self.assertEqual(len(set(ids)), 3)
        events = await listener
        turn_id = events[0].turn_id
        self.assertTrue(all(e.turn_id == turn_id and e.session_id == self.sid for e in events))
        self.assertEqual([e.seq for e in events], list(range(1, len(events) + 1)))
        users = [e for e in events if e.kind == "user.message"]
        self.assertEqual([e.data["steering"] for e in users], [False, True, True])
        self.assertEqual([e.data["message_id"] for e in users], ids)
        self.assertEqual([e.data["text"] for e in events if e.kind == "agent.delta"],
                         ["mock", " answer", "mock", " answer"])
        self.assertEqual(steps, ["first", "third"])
        self.assertEqual(events[-1].data["status"], "completed")
        snapshot = await self.g.session.get(self.sid)
        self.assertEqual([step.type for step in snapshot.steps], ["user", "steer"])
        self.assertEqual([step.id for step in snapshot.steps], [users[0].step_id, users[1].step_id])
        self.assertEqual([m["message_id"] for m in snapshot.transcript if m["role"] == "user"], ids)
        self.assertEqual(snapshot.transcript[-1]["content"], "mock answer")
        self.assertEqual(snapshot.transcript[-1]["message_id"], [e.data["message_id"] for e in events
                                                                 if e.kind == "agent.delta"][-1])

    async def test_call_fn_preserves_repetitions_and_worker_cwd(self):
        (self.directory / "data.txt").write_text("example data", encoding="utf-8")
        old_cwd = os.getcwd()

        async def step(history, agent, metrics):
            if history[-1]["role"] == "user":
                args = json.dumps({"code": 'read("data.txt"); read("data.txt")'})
                return {"role": "assistant", "content": None, "tool_calls": [
                    {"name": "python", "id": "test-call", "arguments": args},
                ]}
            return {"role": "assistant", "content": "done"}

        self.backend(step)
        await asyncio.wait_for(self.g.prompt("read twice"), 5)
        events = await self.events()
        calls = [e for e in events if e.kind == "call.fn"]
        self.assertEqual([(e.data["name"], e.data["argument"]) for e in calls],
                         [("read", "data.txt"), ("read", "data.txt")])
        self.assertEqual({e.data["call_id"] for e in calls}, {"test-call"})
        finished = next(e for e in events if e.kind == "call.finished")
        self.assertTrue(all(e.seq < finished.seq for e in calls))
        self.assertFalse(finished.data["failed"])
        self.assertIn("example data", finished.data["text"])
        self.assertEqual(os.getcwd(), old_cwd)

    async def test_stop_rejects_unapplied_prompt_without_starting_another_turn(self):
        entered, proceed = asyncio.Event(), asyncio.Event()

        async def step(history, agent, metrics):
            entered.set()
            await proceed.wait()

        self.backend(step)
        first = asyncio.create_task(self.g.prompt("first"))
        await entered.wait()
        pending = asyncio.create_task(self.g.prompt("not sent"))
        await asyncio.sleep(0)
        self.t.stop()
        with self.assertRaises(PromptNotAccepted):
            await self.g.prompt("also not sent")
        with self.assertRaises(RuntimeError):
            await self.g.start(self.sid)
        proceed.set()
        await first
        with self.assertRaises(PromptNotAccepted):
            await pending
        self.assertEqual((await self.events())[-1].data["status"], "stopped")
        self.assertEqual([m["content"] for m in (await self.g.session.get(self.sid)).transcript],
                         ["first"])
        await self.t.close()
        self.assertIsNone(await self.t.event())
        self.assertIsNone(await self.t.event())

    async def test_reading_session_does_not_activate_or_start_it(self):
        other = await self.g.session.new(inherit=self.sid)
        snapshot = await self.g.session.get(other)
        self.assertEqual(snapshot.info.model, "mock-model")
        self.assertEqual(snapshot.transcript, [])
        self.assertEqual(self.g.active.info.id, self.sid)
        with self.assertRaises(TimeoutError):
            await asyncio.wait_for(self.t.event(), 0.01)
        active = await self.g.start(other)
        self.assertEqual(active.info.id, other)
        self.assertIsNone(await self.t.event())

    async def test_cancel_before_acceptance_withdraws_steering(self):
        entered, proceed = asyncio.Event(), asyncio.Event()

        async def step(history, agent, metrics):
            entered.set()
            await proceed.wait()
            return {"role": "assistant", "content": "done"}

        self.backend(step)
        await self.g.prompt("first")
        await entered.wait()
        pending = asyncio.create_task(self.g.prompt("withdraw me"))
        await asyncio.sleep(0)
        pending.cancel()
        with self.assertRaises(asyncio.CancelledError):
            await pending
        proceed.set()
        events = await self.events()
        self.assertEqual([e.data["text"] for e in events if e.kind == "user.message"], ["first"])
        self.assertEqual([s.type for s in (await self.g.session.get(self.sid)).steps], ["user"])

    async def test_cancel_after_acceptance_leaves_turn_running(self):
        entered, proceed = asyncio.Event(), asyncio.Event()

        async def step(history, agent, metrics):
            entered.set()
            await proceed.wait()
            return {"role": "assistant", "content": "done"}

        self.backend(step)

        async def submitter():
            await self.g.prompt("keep me")
            await asyncio.Future()

        task = asyncio.create_task(submitter())
        await entered.wait()
        task.cancel()
        with self.assertRaises(asyncio.CancelledError):
            await task
        self.assertTrue(self.t.busy)
        proceed.set()
        events = await self.events()
        self.assertEqual(events[-1].data["status"], "completed")
        snapshot = await self.g.session.get(self.sid)
        self.assertEqual(snapshot.transcript[0]["content"], "keep me")

    async def test_failure_after_acceptance_does_not_reject_prompt(self):
        async def step(history, agent, metrics):
            raise RuntimeError("provider unavailable")

        self.backend(step)
        mid = await self.g.prompt("accepted")
        self.assertEqual((await self.events())[-1].data["status"], "failed")
        snapshot = await self.g.session.get(self.sid)
        self.assertEqual(snapshot.steps[0].status, "failed")
        self.assertEqual(snapshot.steps[0].messages[0].id, mid)

    async def test_unconfigured_session_rejects_without_writing(self):
        self.t.set_model(None)
        with self.assertRaises(PromptNotAccepted):
            await self.g.prompt("not accepted")
        self.assertEqual((await self.g.session.get(self.sid)).steps, ())

    async def test_stop_during_request_stream_and_backoff(self):
        for stage in ("request", "stream", "backoff"):
            entering = asyncio.Event()
            attempts = []

            async def wait(*_):
                entering.set()
                await asyncio.Future()

            class Fake(Backend):
                async def step(self, history, sink):
                    attempts.append(stage)
                    if stage == "backoff":
                        raise ConnectionError("offline")
                    if stage == "stream":
                        await sink.on_text("partial text")
                    await wait()

            self.t._agent._get_backend = AsyncMock(return_value=Fake(None, "model", None, "", []))
            with patch("giorlib.llm.base.asyncio.sleep", side_effect=wait):
                await self.g.prompt(stage)
                await asyncio.wait_for(entering.wait(), 1)
                self.t.stop()
                self.t.stop()
                events = await self.events()
            self.assertEqual(attempts, [stage])
            self.assertEqual(events[-1].data["status"], "stopped")
            saved = await self.g.session.get(self.sid)
            self.assertEqual(saved.steps[-1].status, "stopped")
            if stage == "stream":
                self.assertEqual(saved.transcript[-1]["content"], "partial text")
            self.assertTrue(self.t._events.empty())

    async def test_steering_after_old_limit(self):
        entered, proceed = asyncio.Event(), asyncio.Event()
        count = 0

        async def step(history, agent, metrics):
            nonlocal count
            count += 1
            if count == 52:
                entered.set()
                await proceed.wait()
            if count >= 52:
                return None
            return {"role": "assistant", "tool_calls": [
                {"id": f"call-{count}", "name": "python", "arguments": "{}"}]}

        self.backend(step)
        tool = self.t._agent.tools["python"]
        with patch.object(tool, "run", new=AsyncMock(return_value="ok")) as run:
            first = await self.g.prompt("long turn")
            await asyncio.wait_for(entered.wait(), 3)
            steer = asyncio.create_task(self.g.prompt("late steering"))
            await asyncio.sleep(0)
            proceed.set()
            self.assertNotEqual(await asyncio.wait_for(steer, 3), first)
            final = (await self.events())[-1]
            self.assertEqual(run.await_count, 51)
        self.assertEqual((final.data["status"], final.data["steps"]), ("completed", 53))

    async def test_stop_kills_shell_group_and_resets_python(self):
        async def step(history, agent, metrics):
            if history[-1]["role"] == "tool":
                return None
            if history[-1]["content"] == "again":
                code = "print('clean', 'old_state' not in globals())"
            else:
                # The shell writes its PID so we know the command actually started.
                code = "old_state = True\ntry:\n    sh('echo $$ > shell.pid; sleep 30')\nexcept KeyboardInterrupt:\n    while True: pass"
            return {"role": "assistant", "tool_calls": [{"id": "py", "name": "python",
                        "arguments": json.dumps({"code": code})}]}

        self.backend(step)
        await self.g.prompt("start shell")
        pidfile = self.directory / "shell.pid"
        async with asyncio.timeout(5):
            while not pidfile.exists() or not pidfile.stat().st_size:
                await asyncio.sleep(0.01)
        pid = int(pidfile.read_text())
        worker = self.t._agent.tools["python"].repl.proc
        self.t.stop()
        events = await self.events()
        self.assertEqual(events[-1].data["status"], "stopped")
        self.assertIsNotNone(worker.returncode)
        async with asyncio.timeout(3):
            while True:
                try:
                    os.kill(pid, 0)
                except ProcessLookupError:
                    break
                await asyncio.sleep(0.02)
        await self.g.prompt("again")
        events = await self.events()
        self.assertEqual(events[-1].data["status"], "completed")
        results = [e.data["text"] for e in events if e.kind == "call.finished"]
        self.assertEqual(results, ["clean True\n"])


    async def test_shutdown_during_replacement_reaps_both_workers(self):
        from giorlib.tools.python import PythonTool

        sid = await self.g.session.new()
        previous = self.t._agent.tools["python"].repl.proc
        started, release = asyncio.Event(), asyncio.Event()
        candidates = []
        original = PythonTool.start

        async def pause(tool):
            await original(tool)
            candidates.append(tool.repl.proc)
            started.set()
            await release.wait()

        with patch.object(PythonTool, "start", pause):
            switch = asyncio.create_task(self.g.start(sid))
            await asyncio.wait_for(started.wait(), 3)
            quit_task = asyncio.create_task(self.g.__aexit__(None, None, None))
            try:
                async with asyncio.timeout(3):
                    while self.g._entered:
                        await asyncio.sleep(0)
                release.set()
                with self.assertRaisesRegex(RuntimeError, "closing"):
                    await asyncio.wait_for(switch, 3)
                await asyncio.wait_for(quit_task, 3)
            finally:
                release.set()
                await asyncio.gather(switch, quit_task, return_exceptions=True)
        self.assertIsNone(self.g.active)
        for proc in [previous, *candidates]:
            self.assertIsNotNone(proc.returncode)

    async def test_cancelled_replacement_preserves_previous_worker(self):
        from giorlib.tools.python import PythonTool

        sid = await self.g.session.new()
        started = asyncio.Event()
        candidates = []
        original = PythonTool.start

        async def pause(tool):
            await original(tool)
            candidates.append(tool.repl.proc)
            started.set()
            await asyncio.Future()

        with patch.object(PythonTool, "start", pause):
            switch = asyncio.create_task(self.g.start(sid))
            try:
                await asyncio.wait_for(started.wait(), 3)
            finally:
                switch.cancel()
                await asyncio.gather(switch, return_exceptions=True)
        self.assertTrue(switch.cancelled())
        self.assertIs(self.g.active, self.t)
        self.assertIsNone(self.t._agent.tools["python"].repl.proc.returncode)
        self.assertIsNotNone(candidates[0].returncode)
