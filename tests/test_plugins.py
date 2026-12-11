import asyncio
import tempfile
import tomllib
import unittest
from importlib.metadata import EntryPoint
from pathlib import Path
from unittest.mock import AsyncMock, Mock, patch

import gior_herdr
from giorlib import Giorlib
from giorlib.plugins import GROUP, RUNTIME_KINDS, EventBus, load_plugins
from giorlib.plugins.api import Event as PluginEvent
from giortui.install import install
from giorlib.store import Provider
from giortui.commands import COMMANDS, MENU
from tests.plugin_fixtures import plugin_module


class PluginTests(unittest.IsolatedAsyncioTestCase):
    async def test_dispatch_does_not_wait_for_handler_and_isolates_errors(self):
        bus = EventBus()
        started, finish = asyncio.Event(), asyncio.Event()

        async def slow(config, event):
            started.set()
            await finish.wait()

        async def broken(config, event):
            raise RuntimeError("broken handler")

        bus.add("slow", plugin_module(events={"user.message": slow}), {})
        bus.add("broken", plugin_module(events={"user.message": broken}), {})
        with self.assertLogs("giorlib.plugins", level="ERROR"):
            bus.publish("user.message", {"text": "hello"}, session_id="1")
            self.assertFalse(started.is_set())
            await asyncio.wait_for(started.wait(), timeout=1)
            finish.set()
            await bus.close()

    async def test_only_enabled_modules_load_with_runtime_local_config(self):
        seen = []

        async def start(config, event):
            seen.append((config.get("label"), event.session_id))

        module = plugin_module(events={"session.activated": start})
        points = [EntryPoint(name, target, group) for name, target, group in (
            ("enabled", "example", GROUP), ("disabled", "not_loaded", GROUP),
            ("legacy", "legacy", "gior.plugins.v1"), ("factory", "bad:create", GROUP),
        )]
        with tempfile.TemporaryDirectory() as tmp, \
                patch("giorlib.plugins.entry_points", return_value=points), \
                patch.object(EntryPoint, "load", return_value=module) as load:
            config = Path(tmp) / "plugins.toml"
            self.assertIsInstance(load_plugins(config), EventBus)
            load.assert_not_called()
            config.write_text('[plugins.enabled.config]\nlabel = "first"\n[plugins.disabled]\nenabled = false\n')
            first = load_plugins(config, default_enabled=("enabled", "disabled"))
            config.write_text('[plugins.enabled]\nenabled = true\n[plugins.enabled.config]\nlabel = "second"\n'
                              '[plugins.factory]\nenabled = true\n[plugins.legacy]\nenabled = true\n')
            with self.assertLogs("giorlib.plugins"):
                second = load_plugins(config)
            self.assertEqual(load.call_count, 2)
        first.publish("session.activated", {}, session_id="1")
        second.publish("session.activated", {}, session_id="2")
        await first.close()
        await second.close()
        self.assertEqual(seen, [("first", "1"), ("second", "2")])

    async def test_rename_command_persists_and_emits_only_on_change(self):
        seen = []

        async def capture(config, event):
            seen.append((event.data["title"], g._store.get_session(event.session_id).title))

        bus = EventBus()
        bus.add("capture", plugin_module(events={"session.renamed": capture}), {})
        with patch("giorlib.runtime.load_plugins", return_value=bus):
            async with Giorlib(db_path=":memory:", plugins_file="unused") as g:
                active = await g.start(await g.session.new())
                app = Mock(session=active, ask=AsyncMock(side_effect=["  Новое название  ", None, "Новое название"]))
                rename = COMMANDS["/rename"]
                self.assertIn("/rename", [item.value for item in MENU])
                for _ in range(3):
                    await rename(app, [])
        self.assertEqual([call.kwargs["default"] for call in app.ask.await_args_list],
                         ["", "Новое название", "Новое название"])
        validate = app.ask.await_args.kwargs["validate"]
        self.assertIsNotNone(validate("  "))
        self.assertIsNotNone(validate("one\ntwo"))
        self.assertIsNone(validate("one"))
        self.assertEqual(seen, [("Новое название", "Новое название")])


class PluginInstallTests(unittest.TestCase):
    def test_sources_and_index_go_to_uv_without_shell(self):
        with tempfile.TemporaryDirectory() as tmp, \
                patch("giortui.install.shutil.which", return_value="/bin/uv"), \
                patch("giortui.install._install_command", return_value=3) as call:
            target = Path(tmp) / "packages"
            index = "https://packages.example.org/simple"
            self.assertEqual(install(["--index-url", index, "foo==1", "https://github.com/org/foo", tmp], target), 3)
            command = call.call_args.args[0]
            self.assertIn(str(target), command)
            self.assertEqual(command[-6:], ["--default-index", index, "--", "foo==1",
                                            "git+https://github.com/org/foo", str(Path(tmp).resolve())])

    def test_enables_only_installed_or_refreshed_gior_entry_points(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            target = home / "plugin-packages"
            config = home / "plugins.toml"
            config.write_text("[plugins.disabled]\nenabled = false # keep\n"
                              "[plugins.modern.config]\nlabel = 'example'\n", encoding="utf-8")

            def metadata(package, text):
                directory = target / f"{package}-1.0.dist-info"
                directory.mkdir(parents=True, exist_ok=True)
                (directory / "entry_points.txt").write_text(text, encoding="utf-8")

            metadata("old", "[gior.plugins.v1]\nold = missing:create\n")
            metadata("legacy", "[gior.plugins.v1]\nlegacy = missing:old_factory\n")

            def install_packages(command, timeout):
                metadata("legacy", "[gior.plugins.v1]\nlegacy = missing:new_factory\n")
                metadata("new", "[gior.plugins]\nmodern = missing\nfactory = missing:create\n"
                         "disabled = missing\n[gior.plugins.v2]\nold_v2 = missing:create\n[console_scripts]\nscript = missing:main\n")
                return 0

            with patch("giortui.install.shutil.which", return_value="/bin/uv"), \
                    patch("giortui.install._install_command", side_effect=install_packages):
                self.assertEqual(install(["new", "legacy"], target), 0)
            result = config.read_text(encoding="utf-8")
            self.assertIn("# keep", result)
            self.assertEqual(tomllib.loads(result)["plugins"], {
                "modern": {"enabled": True, "config": {"label": "example"}},
                "disabled": {"enabled": False},
            })

    def test_no_enable_leaves_config_untouched(self):
        with tempfile.TemporaryDirectory() as tmp, \
                patch("giortui.install.shutil.which", return_value="/bin/uv"), \
                patch("giortui.install._install_command", return_value=0), \
                patch("giortui.install._plugin_metadata") as discover:
            self.assertEqual(install(["--no-enable", "foo"], Path(tmp) / "packages"), 0)
            discover.assert_not_called()
            self.assertFalse((Path(tmp) / "plugins.toml").exists())


class RuntimePluginTests(unittest.IsolatedAsyncioTestCase):
    async def test_runtime_fanout_and_lifecycle(self):
        bus, seen = EventBus(), []

        async def capture(config, event):
            seen.append(event)

        async def mutate(config, event):
            event.data["calls"].append({"name": "not a real call"})

        lifecycle = ("app.started", "session.activated", "session.deactivated", "session.renamed", "app.quit")
        bus.add("mutating", plugin_module(events={"step.finished": mutate}), {})
        bus.add("capture", plugin_module(events=dict.fromkeys((*RUNTIME_KINDS, *lifecycle), capture)), {})
        with self.assertRaises(ValueError):
            bus.add("invalid", plugin_module(events={"agent.delta": capture}), {})

        async def step(history, agent, metrics):
            await agent.on_reasoning("thinking")
            await agent.on_text("hello")
            return {"role": "assistant", "content": "hello"}

        with patch("giorlib.runtime.load_plugins", return_value=bus):
            async with Giorlib(db_path=":memory:", plugins_file="plugins.toml") as g:
                g.provider.save(Provider("test"))
                sid = await g.session.new()
                active = await g.start(sid)
                self.assertIs(await g.start(sid), active)
                with self.assertRaises(KeyError):
                    await g.start("missing", reason="resume")
                self.assertIs(g.active, active)
                await active.set_provider("test")
                active.set_model("model")
                active._agent._get_backend = AsyncMock(return_value=Mock(
                    model="model", effort=None, measure_step=step))
                await g.prompt("automatic title")
                runtime = []
                async with asyncio.timeout(3):
                    while event := await active.event():
                        runtime.append(event)
                        if event.kind == "turn.finished":
                            break
                active.rename("automatic title")
                active.rename("changed title")
                other = await g.session.new()
                await g.start(other, reason="new")
                await g.start(sid, reason="resume")
                await g.active.close()
                self.assertIsNone(g.active)

        self.assertTrue({"reasoning.delta", "agent.delta"} <= {e.kind for e in runtime})
        selected = [e for e in runtime if e.kind in RUNTIME_KINDS]
        events_handle = next(e.session for e in seen if e.kind == "session.activated")
        self.assertEqual(events_handle.session_id, sid)
        self.assertEqual([e for e in seen if e.seq is not None], [
            PluginEvent(e.kind, e.data, e.session_id, e.turn_id, e.step_id, e.seq, events_handle) for e in selected])
        self.assertEqual(next(e.data for e in selected if e.kind == "step.finished"), {"calls": []})
        events = [e for e in seen if e.kind in lifecycle]
        self.assertTrue(all(e.seq is e.turn_id is e.step_id is None for e in events))
        self.assertEqual([(e.kind, e.session_id, e.data.get("reason")) for e in events], [
            ("app.started", None, None), ("session.activated", sid, "start"),
            ("session.renamed", sid, None), ("session.renamed", sid, None),
            ("session.deactivated", sid, "new"), ("session.activated", other, "new"),
            ("session.deactivated", other, "resume"), ("session.activated", sid, "resume"),
            ("session.deactivated", sid, "close"), ("app.quit", None, None),
        ])
        self.assertEqual([e.data["title"] for e in events if e.kind == "session.renamed"],
                         ["automatic title", "changed title"])

    async def test_herdr_returns_idle_on_each_outcome_and_releases_once(self):
        bus = EventBus()
        with patch.dict("os.environ", {"HERDR_PANE_ID": "pane-id"}), \
                patch("gior_herdr.shutil.which", return_value="herdr"), \
                patch("gior_herdr._send", new_callable=AsyncMock) as send:
            bus.add("herdr", gior_herdr, {})
            bus.publish("session.activated", {"title": "test"}, session_id="1")
            for outcome in ("completed", "failed", "stopped", "completed"):
                bus.publish("turn.started", {}, session_id="1")
                bus.publish("call.started", {}, session_id="1")
                bus.publish("turn.finished", {"status": outcome}, session_id="1")
            bus.publish("app.quit", {})
            await bus.close()
        commands = [call.args for call in send.await_args_list]
        reports = [cmd[cmd.index("--state") + 1] for cmd in commands if "report-agent" in cmd]
        self.assertEqual(reports, ["idle"] + ["working", "working", "idle"] * 4)
        self.assertIn("release-agent", commands[-1])
        self.assertEqual(sum("release-agent" in cmd for cmd in commands), 1)
