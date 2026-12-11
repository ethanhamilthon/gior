import asyncio
import re
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import AsyncMock, patch

import gior_skills
from giorlib.plugins import EventBus
from giortui.app import AgentApp
from giortui.editor import Editor
from giortui.prompts import Item, Menu
from giortui.references import encode, references


class Key(str):
    def __new__(cls, value="", name=None):
        key = super().__new__(cls, value)
        key.name, key.is_sequence = name, bool(name)
        return key


class ReferenceTests(unittest.TestCase):
    def test_atomic_reference_and_roundtrip(self):
        ref = encode("a } ] \n β", r"/test/a \}]")
        editor = Editor("see " + ref + " now", file_refs=True)
        self.assertEqual(editor.projection()[0], "see @a } ] � β now")
        editor.cur = 4
        editor.handle(Key(name="KEY_RIGHT"), 40)
        self.assertEqual(editor.cur, 4 + len(ref))
        editor.handle(Key(name="KEY_LEFT"), 40)
        self.assertEqual(editor.cur, 4)
        editor.handle(Key(name="KEY_DELETE"), 40)
        self.assertEqual(editor.text, "see  now")
        editor.set(ref)
        editor.handle(Key(name="KEY_BACKSPACE"), 40)
        self.assertEqual(editor.text, "")
        self.assertFalse(list(references("@@@file{x}[relative] @AGENTS.md")))

    def test_shared_menu_viewport(self):
        menu = Menu([Item(str(i), f"item{i}", "description") for i in range(16)])
        menu.move(9)
        scr = SimpleNamespace(width=50)
        lines = [re.sub(r"\x1b\[[0-9;]*m", "", ln) for ln in menu.lines(scr, "Commands")]
        self.assertTrue(lines[0].endswith("10/16 ─"))
        self.assertEqual(len(lines[2:-1]), 6)
        self.assertIn(" > item9", "\n".join(lines))
        menu.filter("unmatched")
        self.assertIn("0/0", menu.lines(SimpleNamespace(width=50, render=lambda t: [t.plain]), "Commands")[0])


class FilePickTests(unittest.IsolatedAsyncioTestCase):
    async def test_tab_navigation_enter_reference_and_cancel(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / ".git").mkdir()
            (root / ".gitignore").write_text(".git\n")
            (root / ".git" / "child").touch()
            outside = root.parent / (root.name + "-shortcut")
            outside.touch()
            self.addCleanup(outside.unlink)
            g = SimpleNamespace(cwd=tmp, filepick=AsyncMock(return_value=[("shortcut", str(outside))]))
            app = AgentApp(g)
            app.session = SimpleNamespace(info=SimpleNamespace(cwd=tmp), busy=False)
            app.input.set("Look at this")
            app.input.cur = 8
            app.on_key(Key("@"))
            pick = app.prompt
            await pick.loading
            self.assertEqual([i.label for i in pick.menu.items], [".git/", ".gitignore", "shortcut"])
            app.on_key(Key("\t", "KEY_TAB"))
            await pick.loading
            self.assertEqual([i.label for i in pick.menu.items], ["../", "child"])
            app.on_key(Key("\r", "KEY_ENTER"))
            await asyncio.wait_for(asyncio.gather(*app.tasks), 3)
            self.assertEqual(app.input.text, "Look at " + encode("child", str(root / ".git" / "child")) + "this")
            app.input.cur = 8
            app.on_key(Key("@"))
            await app.prompt.loading
            app.on_key(Key("s"))
            app.on_key(Key(name="KEY_ESCAPE"))
            await asyncio.wait_for(asyncio.gather(*app.tasks), 3)
            self.assertIsNone(app.prompt)
            self.assertEqual(app.input.text, "Look at @" + encode("child", str(root / ".git" / "child")) + "this")
            self.assertEqual(app.input.cur, 9)
            self.assertEqual(g.filepick.await_count, 2)
            app.on_key(Key(name="KEY_BACKSPACE"))
            app.on_key(Key("@"))
            await app.prompt.loading
            app.on_key(Key("\r", "KEY_ENTER"))
            await asyncio.wait_for(asyncio.gather(*app.tasks), 3)
            self.assertIn(encode(".git", str(root / ".git")), app.input.text)

    async def test_skill_shortcut_inserts_absolute_reference(self):
        with TemporaryDirectory() as tmp:
            home = Path(tmp)
            root = home / "workspace"
            root.mkdir()
            path = home / ".agents" / "skills" / "folder" / "SKILL.md"
            path.parent.mkdir(parents=True)
            path.write_text("---\nname: demo\ndescription: Test skill\n---\n", encoding="utf-8")
            invalid = path.parent.with_name("invalid") / "SKILL.md"
            invalid.parent.mkdir()
            invalid.write_text("---\nname: invalid\n---\n", encoding="utf-8")
            bus = EventBus()
            bus.add("skills", gior_skills, {})
            app = AgentApp(SimpleNamespace(cwd=str(root), filepick=bus.filepick))
            app.session = SimpleNamespace(info=SimpleNamespace(cwd=str(root)), busy=False)
            with patch("gior_skills.Path.home", return_value=home):
                app.on_key(Key("@"))
                pick = app.prompt
                await pick.loading
            self.assertEqual([item.label for item in pick.menu.items], ["skill:demo"])
            app.on_key(Key("\r", "KEY_ENTER"))
            await asyncio.wait_for(asyncio.gather(*app.tasks), 3)
            self.assertEqual(app.input.text, f"@@@file{{skill:demo}}[{path}]")
            self.assertEqual(app.input.projection()[0], "@skill:demo")
