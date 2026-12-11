import json
import sqlite3
import unittest
from os import getcwd
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch
from uuid import UUID

from giorlib.store import Store
from giorlib.store.db import MIGRATIONS


class SessionIdTests(unittest.TestCase):
    def test_short_uuid_collision_retries(self):
        store = Store(":memory:")
        self.addCleanup(store.close)
        with patch("giorlib.store.db.uuid4", side_effect=[
            UUID("31a0fb2c-0000-4000-8000-000000000001"),
            UUID("31a0fb2c-0000-4000-8000-000000000002"),
            UUID("bba17ced-0000-4000-8000-000000000003"),
        ]):
            self.assertEqual(store.create_session().id, "31a0fb2c")
            self.assertEqual(store.create_session().id, "bba17ced")

    def test_migration_keeps_legacy_sessions_and_messages(self):
        original = {"role": "user", "content": "Before migration"}
        following = {"role": "assistant", "content": "After migration"}
        with TemporaryDirectory() as directory:
            path = Path(directory) / "legacy.db"
            db = sqlite3.connect(path)
            with db:
                db.executescript(MIGRATIONS[0])
                db.execute("PRAGMA user_version = 1")
                db.execute("INSERT INTO sessions (id, title) VALUES (47, 'Legacy')")
                db.execute("INSERT INTO messages (session_id, data) VALUES (?, ?)",
                           (47, json.dumps(original)))
            db.close()

            store = Store(path)
            try:
                session = store.last_session()
                self.assertEqual(session.title, "Legacy")
                self.assertRegex(session.id, r"^[0-9a-f]{8}$")
                self.assertEqual(store.messages(session.id), [original])
                self.assertIsNone(session.cwd)
                self.assertEqual(store.list_sessions(cwd=getcwd()), [])
                self.assertIsNone(store.load_usage(session.id).input)
                self.assertEqual(store.activity(session.id), [])
                store.add_message(session.id, following)
            finally:
                store.close()
            store = Store(path)
            try:
                self.assertEqual(store.last_session().id, session.id)
                self.assertEqual(store.messages(session.id), [original, following])
            finally:
                store.close()
