import os
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from gior_skills import available_skills
from giorlib.prompts import system_prompt
from giorlib.repl.host import SIGNATURES
from tests.plugin_fixtures import plugin_module


class BasePromptTests(unittest.TestCase):
    def test_base_prompt_is_only_a_runtime_reference(self):
        prompt = system_prompt("/example/project")
        self.assertIn("Working directory: /example/project", prompt)
        self.assertTrue(prompt.endswith("Built-in helpers available in the REPL:\n" + SIGNATURES))
        for instruction in ("Answer in Markdown", "Be concise", "Read a file before editing", "not the shell or open"):
            self.assertNotIn(instruction, prompt)


class SkillTests(unittest.TestCase):
    @unittest.skipUnless(hasattr(os, "mkfifo"), "requires POSIX FIFOs")
    def test_bundled_prompt_readers_skip_fifos(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "skill").mkdir()
            os.mkfifo(root / "skill" / "SKILL.md")
            os.mkfifo(root / "AGENTS.md")
            subprocess.run([sys.executable, "-c", """
from pathlib import Path
import sys
from gior_local import project_rules
from gior_skills import available_skills
assert project_rules(sys.argv[1]) == ''
assert available_skills(Path(sys.argv[1])) == ''
""", directory], timeout=4, check=True)

    def test_invalid_timestamp_does_not_hide_valid_skill(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            for name, extra in (("broken", "date: 2026-02-30\n"), ("valid", "")):
                path = root / name / "SKILL.md"
                path.parent.mkdir()
                path.write_text(f"---\nname: {name}\ndescription: Test skill\n{extra}---\n", encoding="utf-8")
            skills = available_skills(root)
        self.assertIn('"name": "valid"', skills)
        self.assertNotIn('"name": "broken"', skills)


class PromptPluginTests(unittest.IsolatedAsyncioTestCase):
    async def test_collects_in_id_order_and_isolates_failures(self):
        from giorlib.plugins import EventBus
        from giorlib.plugins.api import PromptContext

        bus = EventBus()
        ctx = PromptContext("/tmp", "session")

        async def second(config, received):
            self.assertEqual(received, ctx)
            return " second "

        async def first(config, received):
            return " first "

        async def broken(config, received):
            raise ValueError("private prompt data")

        bus.add("z", plugin_module(prompt=second, files=lambda config: {"Z": "/z"}), {})
        bus.add("a", plugin_module(prompt=first, files=lambda config: {"": "/bad", "A": "/a"}), {})
        bus.add("b", plugin_module(prompt=broken), {})
        with self.assertLogs("giorlib.plugins", "WARNING") as logged:
            self.assertEqual(await bus.prompt_sections(ctx), ["first", "second"])
        self.assertNotIn("private prompt data", " ".join(logged.output))
        self.assertEqual(await bus.filepick(), [("A", "/a"), ("Z", "/z")])

    async def test_composes_on_each_turn_and_stop_cancels_before_dispatch(self):
        import asyncio
        from unittest.mock import AsyncMock, Mock, patch
        from giorlib import Giorlib, Provider
        from giorlib.plugins import EventBus

        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            async with Giorlib(root, db_path=root / "test.db", plugins_file=root / "plugins.toml") as g:
                bus = EventBus()
                g._plugins = bus
                count = 0
                entered = asyncio.Event()
                cancelled = asyncio.Event()

                async def hook(config, ctx):
                    nonlocal count
                    count += 1
                    self.assertEqual(ctx.cwd, str(root.resolve()))
                    if count == 3:
                        entered.set()
                        try:
                            await asyncio.Future()
                        finally:
                            cancelled.set()
                    return f"Section {count}"

                bus.add("custom", plugin_module(prompt=hook), {})
                g.provider.save(Provider("test", key="unused"))
                active = await g.start(await g.session.new())
                await active.set_provider("test")
                active.set_model("model")
                settings_used = []

                def backend(client, proto, *settings):
                    settings_used.append(settings)
                    return Mock(settings=settings, model="model", effort=None, measure_step=AsyncMock(
                        return_value={"role": "assistant", "content": "done"}))

                async def finish():
                    while (event := await active.event()).kind != "turn.finished":
                        pass
                    return event.data["status"]

                with patch("giorlib.core.agent.make_backend", side_effect=backend):
                    for _ in range(2):
                        await g.prompt("go")
                        self.assertEqual(await asyncio.wait_for(finish(), 5), "completed")
                    await g.prompt("stop before send")
                    await asyncio.wait_for(entered.wait(), 5)
                    active.stop()
                    self.assertEqual(await asyncio.wait_for(finish(), 5), "stopped")
                self.assertTrue(cancelled.is_set())
                self.assertEqual([settings[2] for settings in settings_used[:2]],
                                 [f"{system_prompt(str(root.resolve()))}\n\nSection {i}" for i in (1, 2)])
