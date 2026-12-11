import asyncio
import unittest
from unittest.mock import AsyncMock, Mock, patch

from giorlib import Giorlib, PromptNotAccepted, Provider, UserMessage
from giorlib.plugins import EventBus
from giorlib.plugins.api import SessionInactive
from tests.plugin_fixtures import plugin_module
from giortui.commands import COMMANDS


class PluginSessionTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.bus = EventBus()
        self.g = Giorlib(db_path=":memory:", plugins_file="unused.toml")
        self.events = asyncio.Queue()

        async def collect(config, event):
            self.events.put_nowait(event)

        self.bus.add("capture", plugin_module(events={kind: collect for kind in (
            "app.started", "app.quit", "session.activated", "session.deactivated", "user.message")}), {})
        with patch("giorlib.runtime.load_plugins", return_value=self.bus):
            await self.g.__aenter__()
        self.addAsyncCleanup(self.close_runtime)
        self.assertIsNone((await self.next_event("app.started")).session)

    async def close_runtime(self):
        if self.g._entered:
            await self.g.__aexit__(None, None, None)

    async def next_event(self, kind):
        async with asyncio.timeout(4):
            while (event := await self.events.get()).kind != kind:
                pass
            return event

    async def test_tui_new_resume_and_same_id_invalidation(self):
        sid = await self.g.session.new()
        first = await self.g.start(sid)
        initial = (await self.next_event("session.activated")).session
        captured = initial.state()
        self.assertIs(await self.g.start(sid), first)
        with self.assertRaises(KeyError):
            await self.g.start("missing", reason="resume")
        self.assertEqual(initial.state().info.id, sid)
        app = Mock(g=self.g, session=first, activate=AsyncMock(side_effect=self.g.start))
        await COMMANDS["/new"](app, [])
        outgoing = await self.next_event("session.deactivated")
        self.assertIs(outgoing.session, initial)
        with self.assertRaises(SessionInactive):
            initial.state()
        new = await self.next_event("session.activated")
        self.assertEqual(new.data["reason"], "new")
        self.assertEqual(new.session.session_id, sid)
        self.assertIsNot(new.session, initial)
        self.assertEqual(captured.info.id, sid)
        other = await self.g.session.new()
        self.g._store.add_message(other, {"role": "user", "content": "saved"})
        app.session = self.g.active
        app.pick = AsyncMock(return_value=other)
        await COMMANDS["/resume"](app, [])
        reopened = await self.next_event("session.activated")
        self.assertEqual(reopened.data["reason"], "resume")
        with self.assertRaises(SessionInactive):
            await new.session.prompt("stale submission")
        await self.close_runtime()
        self.assertIsNone((await self.next_event("app.quit")).session)
        with self.assertRaises(SessionInactive):
            reopened.session.state()

    async def test_prompt_is_idle_only_and_prompt_hook_has_detached_state(self):
        received = asyncio.Queue()
        unblock = asyncio.Event()

        async def hook(config, ctx):
            received.put_nowait(ctx)
            await unblock.wait()

        self.bus.add("ctx", plugin_module(prompt=hook), {})
        self.g.provider.save(Provider("configured", key="not-for-plugins"))
        active = await self.g.start(await self.g.session.new())
        handle = (await self.next_event("session.activated")).session
        with self.assertRaises(PromptNotAccepted):
            await handle.prompt("not configured")
        await active.set_provider("configured")
        active.set_model("test")
        with patch("giorlib.core.agent.make_backend", return_value=Mock(settings=None, model="test", effort=None,
                measure_step=AsyncMock(return_value={"role": "assistant", "content": "done"}))):
            accepted = await handle.prompt(UserMessage("kickoff"))
            message = await self.next_event("user.message")
            self.assertIs(message.session, handle)
            self.assertEqual(message.data["message_id"], accepted)
            ctx = await asyncio.wait_for(received.get(), 4)
            self.assertEqual(ctx.session_state.info.provider, "configured")
            self.assertNotIn("not-for-plugins", repr(ctx))
            self.assertFalse(hasattr(ctx, "session"))
            with self.assertRaises(PromptNotAccepted):
                await handle.prompt("no steering")
            with self.assertRaises(RuntimeError):
                await self.g.start(await self.g.session.new())
            self.assertEqual([m["content"] for m in self.g._store.messages(active.info.id)], ["kickoff"])
            unblock.set()
            async with asyncio.timeout(4):
                while (await active.event()).kind != "turn.finished":
                    pass
        self.assertTrue(ctx.session_state.busy)
        self.assertFalse(handle.state().busy)
