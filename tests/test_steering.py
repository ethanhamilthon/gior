import asyncio
import unittest
from unittest.mock import AsyncMock, Mock

from blessed.keyboard import Keystroke

from giortui.app import AgentApp


class SteeringTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.g = Mock(prompt=AsyncMock())
        self.app = AgentApp(self.g)
        self.app.session = Mock(busy=True, stopping=False, check_ready=Mock(return_value=None))

    async def test_chat_and_absolute_paths_steer_an_active_turn(self):
        for text in ("Use the other file", "/tmp/example.png"):
            with self.subTest(text=text):
                self.app.input.set(text)
                self.assertFalse(self.app.slash_open())
                self.app.submit()
                self.assertEqual(self.app.steering, text)
                self.assertEqual(self.app.flash, "")
                self.assertEqual(self.app.input.text, text)
                await asyncio.gather(*self.app.tasks)
                self.g.prompt.assert_awaited_with(text)

    async def test_running_turn_blocks_slash_commands_not_chat(self):
        self.app.input.set("/resume")
        self.app.slash.filter("/resume")
        self.app.on_key(Keystroke("\r"))
        self.assertEqual(self.app.input.text, "/resume")
        self.assertIn("unavailable during a turn", self.app.flash)
        self.assertIsNone(self.app.steering)
        self.assertIsNone(self.app.command)

    async def test_steering_queues_even_before_turn_task_starts(self):
        self.app.session.busy = False

        async def prompt(messages):
            self.app.session.busy = True
            await asyncio.sleep(0)

        self.g.prompt.side_effect = prompt
        self.app.input.set("First message")
        self.app.submit()
        self.app.input.set("Second message")
        self.app.submit()
        self.assertEqual(self.app.steering, "Second message")
        await asyncio.gather(*self.app.tasks)
        self.assertEqual([c.args[0] for c in self.g.prompt.await_args_list],
                         ["First message", "Second message"])


    async def test_picker_navigation_and_escape_while_busy(self):
        self.app.on_key(Keystroke("/"))
        self.assertTrue(self.app.slash_open())
        first = self.app.slash.selected().value
        self.app.on_key(Keystroke("", 1, "KEY_DOWN"))
        self.assertNotEqual(self.app.slash.selected().value, first)
        self.app.on_key(Keystroke("", 1, "KEY_UP"))
        self.assertEqual(self.app.slash.selected().value, first)
        esc = Keystroke("\x1b", 1, "KEY_ESCAPE")
        self.app.on_key(esc)
        self.assertFalse(self.app.slash_open())
        self.app.session.stop.assert_not_called()
        self.app.on_key(esc)
        self.app.session.stop.assert_called_once()

    async def test_pending_submission_and_idle_support_completion(self):
        self.app.session.busy = False
        for pending in (True, False):
            self.app.submission = asyncio.get_running_loop().create_future() if pending else None
            try:
                for char in "/mo":
                    self.app.on_key(Keystroke(char))
                self.assertTrue(self.app.slash_open())
                self.app.on_key(Keystroke("\t"))
                self.assertEqual(self.app.input.text, "/model ")
            finally:
                if self.app.submission is not None:
                    self.app.submission.cancel()
                self.app.input.set("")

    async def test_enter_runs_allowed_command(self):
        self.app.run_command = AsyncMock()
        for char in "/qui":
            self.app.on_key(Keystroke(char))
        self.app.on_key(Keystroke("\r"))
        await self.app.command
        self.app.run_command.assert_awaited_once()
        self.assertEqual(self.app.history, ["/quit"])
        self.assertIsNone(self.app.steering)

    async def test_modal_takes_escape_priority(self):
        self.app.input.set("/")
        self.app.prompt = Mock()
        esc = Keystroke("\x1b", 1, "KEY_ESCAPE")
        self.app.on_key(esc)
        self.app.prompt.key.assert_called_once()
        self.assertEqual(self.app.input.text, "/")
        self.app.session.stop.assert_not_called()
