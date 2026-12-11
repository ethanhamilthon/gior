import base64
import io
import json
import random
import sqlite3
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import Mock

from PIL import Image

from giorlib.core.agent import Agent
from giorlib.utils.images import SOURCE_MAX_BYTES, VIEW_MAX_BYTES, VIEW_MAX_SIDE, load_image
from giorlib.llm.chat import to_chat
from giorlib.llm.responses import to_input
from giorlib.repl import Repl
from giorlib.store import Store
from giorlib.store.db import MIGRATIONS


def encoded(data: bytes) -> str:
    return base64.b64encode(data).decode()


def fixture(fmt, size=(16, 12)):
    output = io.BytesIO()
    Image.new("RGB", size, "red").save(output, format=fmt)
    return output.getvalue()


def decoded(image):
    data = base64.b64decode(image["data"])
    with Image.open(io.BytesIO(data)) as pixels:
        pixels.load()
        return data, pixels.copy()


class ImageResumeTests(unittest.IsolatedAsyncioTestCase):
    async def test_view_keeps_bytes_in_memory_and_resume_reloads_from_paths(self):
        with TemporaryDirectory() as directory:
            folder = Path(directory).resolve()
            db_path = folder / "gior.db"
            photo, missing, invalid = (folder / name for name in ("photo.png", "missing.png", "invalid.png"))
            original = fixture("PNG")
            for path in (photo, missing, invalid):
                path.write_bytes(original)
            with self.subTest("live session"):
                repl = Repl()
                try:
                    code = "; ".join(f"view({str(path)!r})" for path in (photo, missing, invalid))
                    result = await repl.run(code, lambda _: None)
                finally:
                    await repl.stop()
                self.assertFalse(result.error, result.output)
                store = Store(db_path)
                try:
                    agent = Agent(store, [], Mock())
                    sid = agent.session.id
                    agent._tool_result("call", result.output, result.images)
                    stored, = store.messages(sid)
                    self.assertEqual(stored["image_paths"], [str(photo), str(missing), str(invalid)])
                    self.assertNotIn("images", stored)
                    self.assertTrue(all(encoded(original) not in payload
                                        for (payload,) in store.db.execute("SELECT payload FROM messages")))
                    self.assertEqual(agent.history[-1]["images"][0]["data"], encoded(original))
                finally:
                    store.close()

            changed = fixture("JPEG")
            photo.write_bytes(changed)
            missing.unlink()
            invalid.write_text("not an image")
            store = Store(db_path)
            try:
                agent = Agent(store, [], Mock())
                self.assertIsNotNone(await agent.resume_session(sid))
                message, = agent.history
                self.assertEqual(message["content"], result.output)
                self.assertEqual(message["images"], [
                    {"name": str(photo), "mime": "image/jpeg", "data": encoded(changed)},
                ])
                self.assertEqual(store.messages(sid), [stored])
                url = f"data:image/jpeg;base64,{encoded(changed)}"
                self.assertEqual(to_chat("system", agent.history)[-1]["content"][1]["image_url"]["url"], url)
                self.assertEqual(to_input(agent.history)[-1]["content"][1]["image_url"], url)
            finally:
                store.close()

    def test_migration_replaces_legacy_inline_images_with_paths(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "gior.db"
            image = {"name": "/some/photo.png", "mime": "image/png", "data": "a" * 20000}
            message = {"role": "tool", "call_id": "test", "content": "attached"}
            db = sqlite3.connect(path)
            try:
                with db:
                    db.executescript("\n".join(MIGRATIONS[:3]))
                    db.execute("PRAGMA user_version = 3")
                    db.execute("INSERT INTO sessions (id, short_id) VALUES (1, 'legacy')")
                    db.execute("INSERT INTO messages (session_id, data) VALUES (1, ?)",
                               (json.dumps(dict(message, images=[image])),))
            finally:
                db.close()
            store = Store(path)
            try:
                self.assertEqual(store.messages("legacy"), [dict(message, image_paths=[image["name"]])])
            finally:
                store.close()
            self.assertNotIn(b"a" * 1000, path.read_bytes())


    async def test_resume_reapplies_explicit_modes_and_caps(self):
        with TemporaryDirectory() as directory:
            photo = Path(directory) / "photo.png"
            photo.write_bytes(fixture("PNG", (800, 400)))
            repl = Repl()
            try:
                result = await repl.run(f'view({str(photo)!r}, "x4"); view({str(photo)!r})', lambda _: None)
                self.assertFalse(result.error, result.output)
                invalid = await repl.run(f'view({str(photo)!r}, "wrong")', lambda _: None)
                self.assertTrue(invalid.error)
                self.assertIn('"auto", "x2", or "x4"', invalid.output)
                self.assertFalse(invalid.images)
            finally:
                await repl.stop()
            store = Store(":memory:")
            try:
                agent = Agent(store, [], Mock())
                sid = agent.session.id
                agent._tool_result("call", result.output, result.images)
                self.assertEqual(decoded(result.images[0])[1].size, (200, 100))
                photo.write_bytes(fixture("PNG", (6000, 4000)))
                agent = Agent(store, [], Mock())
                self.assertIsNotNone(await agent.resume_session(sid))
                images = agent.history[-1]["images"]
                self.assertEqual([decoded(image)[1].size for image in images], [(1500, 1000), (2800, 1867)])
            finally:
                store.close()


class ImagePreparationTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = Path(tmp.name) / "image.png"

    def prepare(self, mode="auto"):
        before = self.path.read_bytes()
        result, size = load_image(self.path, mode)
        data, pixels = decoded(result)
        self.assertEqual(len(data), size)
        self.assertLessEqual(size, VIEW_MAX_BYTES)
        self.assertLessEqual(max(pixels.size), VIEW_MAX_SIDE)
        self.assertEqual(self.path.read_bytes(), before)
        return data, pixels

    def test_auto_passes_through_at_inclusive_limits(self):
        original = fixture("PNG", (VIEW_MAX_SIDE, 2))
        original += bytes(VIEW_MAX_BYTES - len(original))
        self.path.write_bytes(original)
        self.assertEqual(load_image(self.path), load_image(self.path, "auto"))
        self.assertEqual(self.prepare()[0], original)

    def test_pixel_cap_for_both_orientations(self):
        for size, expected in [((6000, 4000), (2800, 1867)), ((4000, 6000), (1867, 2800))]:
            self.path.write_bytes(fixture("PNG", size))
            self.assertEqual(self.prepare()[1].size, expected)
            self.assertEqual(self.prepare("x2")[1].size, expected)

    def test_only_byte_cap_exceeded(self):
        size = (1250, 1000)
        Image.frombytes("RGB", size, random.Random(0).randbytes(3 * size[0] * size[1])).save(self.path)
        self.assertGreater(self.path.stat().st_size, VIEW_MAX_BYTES)
        self.assertLess(self.prepare()[1].width, size[0])

    def test_forced_modes_preserve_alpha(self):
        Image.new("RGBA", (240, 120), (10, 20, 30, 128)).save(self.path)
        for mode, size in [("x2", (120, 60)), ("x4", (60, 30))]:
            _, pixels = self.prepare(mode)
            self.assertEqual(pixels.size, size)
            self.assertEqual(pixels.getpixel((4, 4))[-1], 128)

    def test_animation_only_passes_through(self):
        first = Image.new("RGB", (300, 120), "red")
        second = Image.new("RGB", first.size, "blue")
        first.save(self.path, format="GIF", save_all=True, append_images=[second], duration=100)
        self.assertEqual(self.prepare()[0], self.path.read_bytes())
        with self.assertRaisesRegex(ValueError, "animated"):
            load_image(self.path, "x2")

    def test_invalid_image_mode_and_source_bound(self):
        with self.assertRaisesRegex(ValueError, "auto"):
            load_image(self.path, [])
        self.path.write_bytes(b"not an image")
        with self.assertRaisesRegex(ValueError, "could not prepare"):
            load_image(self.path)
        with self.path.open("wb") as file:
            file.truncate(SOURCE_MAX_BYTES + 1)
        with self.assertRaisesRegex(ValueError, "32 MiB"):
            load_image(self.path)
