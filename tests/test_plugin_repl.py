import asyncio
import unittest
from importlib.metadata import EntryPoint
from pathlib import Path
from tempfile import TemporaryDirectory
from types import ModuleType
from unittest.mock import patch

from giorlib import Giorlib
from giorlib.plugins import EventBus, GROUP
from giorlib.plugins.api import on, repl_function
from giorlib.repl import Repl
from tests.plugin_fixtures import plugin_module


class PluginReplTests(unittest.IsolatedAsyncioTestCase):
    async def make_repl(self, *callbacks):
        bus = EventBus()
        bus.add("example", plugin_module(*callbacks), {"tag": "example"})
        repl = Repl(functions=bus.repl_functions)
        await repl.start()
        self.addAsyncCleanup(repl.stop)
        return repl

    async def run_code(self, repl, code):
        return await asyncio.wait_for(repl.run(code, lambda _: None), 5)

    async def test_round_trip_and_sanitized_errors(self):
        @repl_function("lookup")
        async def lookup(config, /, query, *, limit=1):
            return {"source": config["tag"], "results": [query] * limit}

        @repl_function("broken")
        async def broken(config, /):
            raise ValueError("private secret")

        @repl_function("unsupported")
        async def unsupported(config, /, huge=False):
            return "x" * (2 ** 20) if huge else {1: "invalid"}

        repl = await self.make_repl(lookup, broken, unsupported)
        result = await self.run_code(repl, 'r = lookup("abc", limit=2); print(r["source"], r["results"]); lookup("next")')
        self.assertFalse(result.error)
        self.assertIn("example ['abc', 'abc']", result.output)
        self.assertIn("'results': ['next']", result.output)
        self.assertEqual(result.calls, {"lookup": 2})
        for code, category in (
            ('lookup(object())', 'invalid arguments'), ('lookup(float("nan"))', 'invalid arguments'),
            ('lookup("x" * (2 ** 20))', 'request too large'), ('broken()', 'callback failed'),
            ('lookup("abc", config={})', 'callback failed'), ('unsupported()', 'invalid result'),
            ('unsupported(huge=True)', 'reply too large'),
        ):
            result = await self.run_code(repl, code)
            self.assertTrue(result.error)
            self.assertIn(category, result.output)
            self.assertNotIn("private secret", result.output)
        await repl.restart()
        self.assertFalse((await self.run_code(repl, 'lookup("after reset")')).error)

    async def test_timeout_interrupt_worker_death_and_stop(self):
        entered, cancelled, release = asyncio.Event(), asyncio.Event(), asyncio.Event()

        @repl_function("wait_here")
        async def wait_here(config, /, resist=False):
            entered.set()
            try:
                await asyncio.Future()
            except asyncio.CancelledError:
                cancelled.set()
                if resist:
                    await release.wait()
                    return "late reply"
                raise

        @repl_function("normal")
        async def normal(config, /):
            return 42

        repl = await self.make_repl(wait_here, normal)
        with patch("giorlib.repl.bridge.CALL_TIMEOUT", 0.05):
            result = await self.run_code(repl, "wait_here(resist=True)")
        self.assertIn("timed out", result.output)
        await asyncio.wait_for(cancelled.wait(), 2)
        release.set()
        self.assertEqual((await self.run_code(repl, "normal()")).output.strip(), "42")
        for action in ("interrupt", "kill", "stop"):
            entered.clear()
            cancelled.clear()
            task = asyncio.create_task(self.run_code(repl, "wait_here()"))
            await asyncio.wait_for(entered.wait(), 4)
            if action == "interrupt":
                repl.interrupt()
            elif action == "kill":
                repl.proc.kill()
            else:
                await repl.stop()
            await asyncio.wait_for(cancelled.wait(), 3)
            self.assertTrue((await task).error)
            self.assertEqual((await self.run_code(repl, "normal()")).output.strip(), "42")

    async def test_preimported_module_isolates_config_and_exposes_only_python(self):
        module = ModuleType("configured_plugin")
        exec('from giorlib.plugins.api import filepick, on, repl_function, system_prompt\n\nreceived = []\n\n@on("session.activated")\nasync def activated(config, event):\n    received.append(config["label"])\n\n@system_prompt\nasync def section(config, ctx):\n    return "section: " + config["label"]\n\n@filepick\ndef files(config):\n    return {config["label"]: "/test"}\n\n@repl_function("which_config")\nasync def which(config, /):\n    return config["label"]\n', vars(module))
        point = EntryPoint("example", module.__name__, GROUP)
        with TemporaryDirectory() as directory:
            root = Path(directory)
            a, b = (root / name for name in ("a.toml", "b.toml"))
            for config in (a, b):
                config.write_text(f'[plugins.example]\nenabled = true\n[plugins.example.config]\nlabel = "{config.stem}"\n')
            with patch.dict("sys.modules", {module.__name__: module}), \
                    patch("giorlib.plugins.entry_points", return_value=[point]):
                async with Giorlib(root, db_path=":memory:", plugins_file=a) as left, \
                        Giorlib(root, db_path=":memory:", plugins_file=b) as right:
                    for runtime, label in ((left, "a"), (right, "b"), (left, "a")):
                        active = runtime.active or await runtime.start(await runtime.session.new())
                        self.assertEqual(set(active._agent.tools), {"python"})
                        self.assertEqual(await runtime.filepick(), [(label, "/test")])
                        self.assertEqual(await runtime._plugins.prompt_sections(active._plugin_prompt_context()),
                                         [f"section: {label}"])
                        repl = active._agent.tools["python"].repl
                        self.assertEqual((await self.run_code(repl, "which_config()")).output.strip(), repr(label))
                    replacement = await left.start(await left.session.new(), reason="new")
                    reply = await self.run_code(replacement._agent.tools["python"].repl, "which_config()")
                    self.assertEqual(reply.output.strip(), "'a'")
        self.assertEqual(module.received, ["a", "b", "a"])

    async def test_declarations_are_local_and_conflicts_are_atomic(self):
        async def local(config, /):
            return None

        self.assertIs(repl_function("lookup")(local), local)
        bus = EventBus()
        module = plugin_module(local)
        bus.add("first", module, {})
        with self.assertRaisesRegex(ValueError, "conflicting"):
            bus.add("second", module, {})
        for invalid in ("read", "list", "class", "not-valid", "PluginFunctionError"):
            async def another(config, /):
                return None
            with self.assertRaisesRegex(ValueError, "invalid or conflicting"):
                bus.add("bad", plugin_module(repl_function(invalid)(another)), {})
        async def doubled(config, event):
            pass
        with self.assertRaisesRegex(ValueError, "duplicate"):
            bus.add("bad", plugin_module(on("app.quit")(on("app.quit")(doubled))), {})
        imported = ModuleType("importing")
        imported.callback = local
        bus.add("importing", imported, {})
        self.assertEqual(list(bus.repl_functions), ["lookup"])
        await bus.close()
