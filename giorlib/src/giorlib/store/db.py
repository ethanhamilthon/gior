"""SQLite storage: providers, sessions, messages. Schema migrations via PRAGMA user_version."""
from __future__ import annotations

import json, os, sqlite3
from dataclasses import asdict
from pathlib import Path
from uuid import uuid4

from giorlib.metrics import SessionUsage, StepMetrics
from giorlib.store.history import flatten
from giorlib.store.models import Activity, Message, Provider, Session, Step, StepUsage

MIGRATIONS = [
    """
    CREATE TABLE providers (
        name       TEXT PRIMARY KEY,
        base       TEXT,
        key        TEXT,
        proto      TEXT NOT NULL DEFAULT 'chat',
        headers    TEXT NOT NULL DEFAULT '{}',
        created_at TEXT NOT NULL DEFAULT (datetime('now'))
    );
    CREATE TABLE sessions (
        id         INTEGER PRIMARY KEY AUTOINCREMENT,
        title      TEXT,
        provider   TEXT REFERENCES providers(name) ON UPDATE CASCADE ON DELETE SET NULL,
        model      TEXT,
        effort     TEXT,
        created_at TEXT NOT NULL DEFAULT (datetime('now')),
        updated_at TEXT NOT NULL DEFAULT (datetime('now'))
    );
    CREATE TABLE messages (
        id         INTEGER PRIMARY KEY AUTOINCREMENT,
        session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
        data       TEXT NOT NULL,
        created_at TEXT NOT NULL DEFAULT (datetime('now'))
    );
    CREATE INDEX messages_session ON messages(session_id, id);
    """,
    """
    ALTER TABLE sessions ADD COLUMN short_id TEXT;
    CREATE UNIQUE INDEX sessions_short_id ON sessions(short_id);
    """,
    """
    ALTER TABLE sessions ADD COLUMN cwd TEXT;
    ALTER TABLE sessions ADD COLUMN usage TEXT NOT NULL DEFAULT '{}';
    CREATE INDEX sessions_cwd ON sessions(cwd, updated_at);
    CREATE TABLE activity (
        id INTEGER PRIMARY KEY,
        session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
        after_message INTEGER NOT NULL,
        data TEXT NOT NULL
    );
    CREATE INDEX activity_session ON activity(session_id, after_message, id);
    """,
    "PRAGMA secure_delete = ON;",  # scrub legacy inline image data when rewriting rows
    """
    ALTER TABLE messages RENAME TO legacy_messages;
    ALTER TABLE activity RENAME TO legacy_activity;
    ALTER TABLE sessions ADD COLUMN context_reset_seq INTEGER;
    CREATE TABLE steps (
        id TEXT PRIMARY KEY NOT NULL,
        session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
        seq INTEGER NOT NULL,
        type TEXT NOT NULL,
        status TEXT NOT NULL DEFAULT 'running',
        turn_id TEXT,
        usage TEXT,
        started_at TEXT NOT NULL DEFAULT (datetime('now')),
        finished_at TEXT,
        UNIQUE (session_id, seq)
    );
    CREATE TABLE messages (
        id TEXT PRIMARY KEY NOT NULL,
        step_id TEXT NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
        seq INTEGER NOT NULL,
        type TEXT NOT NULL,
        payload TEXT NOT NULL,
        adapter_data TEXT,
        created_at TEXT NOT NULL DEFAULT (datetime('now')),
        UNIQUE (step_id, seq)
    );
    CREATE TABLE activities (
        id INTEGER PRIMARY KEY,
        step_id TEXT NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
        seq INTEGER NOT NULL,
        type TEXT NOT NULL,
        after_message INTEGER NOT NULL,
        payload TEXT NOT NULL,
        UNIQUE (step_id, seq)
    );
    """,
]

# Keep the original integer key for message foreign keys. Expose only the short ID.
SESSION_COLS = "short_id AS id, title, provider, model, effort, created_at, updated_at, cwd"


def _message_for_storage(msg: dict) -> dict:
    if msg.get("role") != "tool" or "images" not in msg:
        return msg
    stored = dict(msg)
    images = stored.pop("images")
    stored["image_paths"] = [image["name"] for image in images]
    modes = {str(i): image["compress"] for i, image in enumerate(images) if "compress" in image}
    if modes:
        stored["_image_modes"] = modes
    return stored


class Store:
    def __init__(self, path: Path | str) -> None:
        path = Path(path)
        if str(path) != ":memory:":
            path.parent.mkdir(parents=True, exist_ok=True)
        new = not path.exists()
        self.db = sqlite3.connect(path)
        if new and str(path) != ":memory:":
            os.chmod(path, 0o600)  # contains API keys
        self.db.row_factory = sqlite3.Row
        try:
            self.db.execute("PRAGMA foreign_keys = ON")
            self.db.execute("PRAGMA secure_delete = ON")
            self._migrate()
        except BaseException:
            self.db.close()
            raise

    def _migrate(self) -> None:
        v = self.db.execute("PRAGMA user_version").fetchone()[0]
        if v > len(MIGRATIONS):
            raise RuntimeError(f"Gior database version {v} is newer than this library supports")
        for i, sql in enumerate(MIGRATIONS[v:], start=v + 1):
            with self.db:
                self.db.executescript("BEGIN IMMEDIATE;\n" + sql)
                if i == 2:
                    ids = self.db.execute("SELECT id FROM sessions WHERE short_id IS NULL").fetchall()
                    for (rowid,) in ids:
                        self.db.execute("UPDATE sessions SET short_id = ? WHERE id = ?",
                                        (self._new_session_id(), rowid))
                if i == 4:
                    ids = self.db.execute("SELECT id FROM messages WHERE data LIKE ?", ('%"images"%',)).fetchall()
                    for (mid,) in ids:
                        (data,) = self.db.execute("SELECT data FROM messages WHERE id = ?", (mid,)).fetchone()
                        msg = json.loads(data)
                        stored = _message_for_storage(msg)
                        if stored is not msg:
                            self.db.execute("UPDATE messages SET data = ? WHERE id = ?",
                                            (json.dumps(stored, ensure_ascii=False), mid))
                if i == 5:
                    self._import_legacy()
                self.db.execute(f"PRAGMA user_version = {i}")

    def close(self) -> None:
        self.db.close()

    # ---- providers
    @staticmethod
    def _provider(r: sqlite3.Row) -> Provider:
        return Provider(r["name"], r["base"], r["key"], r["proto"], json.loads(r["headers"]))

    def list_providers(self) -> list[Provider]:
        return [self._provider(r) for r in self.db.execute("SELECT * FROM providers ORDER BY name")]

    def get_provider(self, name: str) -> Provider | None:
        r = self.db.execute("SELECT * FROM providers WHERE name = ?", (name,)).fetchone()
        return self._provider(r) if r else None

    def save_provider(self, p: Provider) -> None:
        with self.db:
            self.db.execute(
                """INSERT INTO providers (name, base, key, proto, headers) VALUES (?, ?, ?, ?, ?)
                   ON CONFLICT(name) DO UPDATE SET base=excluded.base, key=excluded.key,
                   proto=excluded.proto, headers=excluded.headers""",
                (p.name, p.base, p.key, p.proto, json.dumps(p.headers)),
            )

    def delete_provider(self, name: str) -> bool:
        with self.db:
            return self.db.execute("DELETE FROM providers WHERE name = ?", (name,)).rowcount > 0

    # ---- sessions
    @staticmethod
    def _session(r: sqlite3.Row) -> Session:
        return Session(**{k: r[k] for k in r.keys()})

    def _new_session_id(self) -> str:
        # Call with the write lock held so a candidate stays free until it is saved.
        while True:
            sid = uuid4().hex[:8]
            if not self.db.execute("SELECT 1 FROM sessions WHERE short_id = ?", (sid,)).fetchone():
                return sid

    def create_session(self, provider: str | None = None, model: str | None = None,
                       effort: str | None = None, *, cwd: str | None = None) -> Session:
        cwd = os.path.realpath(cwd if cwd is not None else os.getcwd())
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            sid = self._new_session_id()
            self.db.execute(
                "INSERT INTO sessions (short_id, provider, model, effort, cwd) VALUES (?, ?, ?, ?, ?)",
                (sid, provider, model, effort, cwd),
            )
        return self.get_session(sid)  # type: ignore[return-value]

    def get_session(self, sid: str) -> Session | None:
        r = self.db.execute(f"SELECT {SESSION_COLS} FROM sessions WHERE short_id = ?", (sid,)).fetchone()
        return self._session(r) if r else None

    def last_session(self, *, cwd: str | None = None) -> Session | None:
        sessions = self.list_sessions(limit=1, cwd=cwd)
        return sessions[0] if sessions else None

    def list_sessions(self, limit: int | None = 20, *, cwd: str | None = None,
                      resumable_from: str | None = None) -> list[Session]:
        conditions, params = [], []
        if cwd is not None:
            conditions.append("cwd = ?")
            params.append(os.path.realpath(cwd))
        if resumable_from is not None:
            conditions.append("short_id != ? AND EXISTS (SELECT 1 FROM steps JOIN messages ON messages.step_id = steps.id WHERE steps.session_id = sessions.id)")
            params.append(resumable_from)
        where = "WHERE " + " AND ".join(conditions) if conditions else ""
        rows = self.db.execute(
            f"SELECT {SESSION_COLS} FROM sessions {where} ORDER BY updated_at DESC, sessions.id DESC LIMIT ?",
            (*params, -1 if limit is None else limit),
        )
        return [self._session(r) for r in rows]

    def update_session(self, s: Session, *, reset_context: bool = False) -> None:
        with self.db:
            self.db.execute(
                """UPDATE sessions SET title=?, provider=?, model=?, effort=?,
                   context_reset_seq=CASE WHEN ? THEN COALESCE(
                       (SELECT MAX(seq) FROM steps WHERE session_id=sessions.id), 0)
                       ELSE context_reset_seq END,
                   updated_at=datetime('now') WHERE short_id=?""",
                (s.title, s.provider, s.model, s.effort, reset_context, s.id),
            )

    def load_usage(self, sid: str) -> SessionUsage:
        row = self.db.execute("SELECT usage, context_reset_seq FROM sessions WHERE short_id=?", (sid,)).fetchone()
        if row is None:
            return SessionUsage()
        total = SessionUsage(**json.loads(row["usage"]))
        last_seq = 0
        for last_seq, usage in self.db.execute("""SELECT seq, steps.usage FROM steps
            JOIN sessions ON steps.session_id=sessions.id WHERE short_id=? AND steps.usage IS NOT NULL
            ORDER BY seq""", (sid,)):
            total.add(StepMetrics(**json.loads(usage)))
        if row["context_reset_seq"] is not None and last_seq <= row["context_reset_seq"]:
            total.context = None
        return total

    def _insert_step(self, sid, kind, turn_id):
        step_id = uuid4().hex
        self.db.execute("""INSERT INTO steps (id, session_id, seq, type, turn_id)
            SELECT ?, sessions.id, COALESCE((SELECT MAX(seq) FROM steps WHERE session_id=sessions.id), 0)+1,
                   ?, ? FROM sessions WHERE short_id=?""", (step_id, kind, turn_id, sid))
        return step_id

    def begin_step(self, sid: str, kind: str, turn_id: str, inputs: list[str]) -> tuple[str, list[str]]:
        with self.db:
            step_id = self._insert_step(sid, kind, turn_id)
            ids = [self._insert_message(step_id, "user", {"content": text}) for text in inputs]
            self._touch(sid)
        return step_id, ids

    def finish_step(self, step_id: str, status: str) -> None:
        with self.db:
            self.db.execute("UPDATE steps SET status=?, finished_at=datetime('now') WHERE id=?", (status, step_id))

    def save_step_usage(self, step_id: str, metrics: StepMetrics) -> None:
        usage = asdict(metrics)
        usage.pop("started")
        with self.db:
            self.db.execute("UPDATE steps SET usage=? WHERE id=?", (json.dumps(usage), step_id))

    def _insert_message(self, step_id, kind, payload, *, private=None, created_at=None, mid=None):
        mid = mid or uuid4().hex
        self.db.execute("""INSERT INTO messages (id, step_id, seq, type, payload, adapter_data, created_at)
            VALUES (?, ?, (SELECT COALESCE(MAX(seq), 0)+1 FROM messages WHERE step_id=?), ?, ?, ?,
                    COALESCE(?, datetime('now')))""", (mid, step_id, step_id, kind,
            json.dumps(payload, ensure_ascii=False), json.dumps(private) if private else None, created_at))
        return mid

    def _record_message(self, step_id, msg, created_at=None, mid=None):
        payload = dict(_message_for_storage(msg))
        kind = {"user": "user", "assistant": "agent", "tool": "output"}[payload.pop("role")]
        calls = payload.pop("tool_calls", ())
        paths = payload.pop("image_paths", ())
        modes = payload.pop("_image_modes", {})
        private = {key: payload.pop(key) for key in ("raw", "_origin") if key in payload}
        mid = self._insert_message(step_id, kind, payload, private=private, created_at=created_at, mid=mid)
        for call in calls:
            self._insert_message(step_id, "call", {"call_id": call["id"], "name": call["name"],
                                                  "arguments": call["arguments"]}, created_at=created_at)
        for index, path in enumerate(paths):
            attachment = {"path": path, "call_id": payload.get("call_id")}
            if str(index) in modes:
                attachment["compress"] = modes[str(index)]
            self._insert_message(step_id, "image", attachment, created_at=created_at)
        return mid

    def _touch(self, sid):
        self.db.execute("UPDATE sessions SET updated_at=datetime('now') WHERE short_id=?", (sid,))

    def add_message(self, sid: str, msg: dict, *, step_id: str | None = None, mid: str | None = None) -> str:
        with self.db:
            if step_id is None:  # internal callers importing flat history
                step_id = self._insert_step(sid, "legacy", None)
                self.db.execute("UPDATE steps SET status='completed', finished_at=started_at WHERE id=?", (step_id,))
            mid = self._record_message(step_id, msg, mid=mid)
            self._touch(sid)
        return mid

    def _insert_activity(self, step_id, after_message, data):
        payload = dict(data)
        kind = payload.pop("kind")
        self.db.execute("""INSERT INTO activities (step_id, seq, type, after_message, payload)
            VALUES (?, (SELECT COALESCE(MAX(seq), 0)+1 FROM activities WHERE step_id=?), ?, ?, ?)""",
            (step_id, step_id, kind, after_message, json.dumps(payload, ensure_ascii=False)))

    def add_activity(self, step_id: str, after_message: int, data: dict) -> None:
        with self.db:
            self._insert_activity(step_id, after_message, data)

    def _rows(self, table, sid):
        # The table name is an internal constant, not input.
        return self.db.execute(f"""SELECT r.* FROM {table} r JOIN steps ON r.step_id=steps.id
            JOIN sessions ON steps.session_id=sessions.id WHERE sessions.short_id=?
            ORDER BY steps.seq, r.seq""", (sid,))

    def messages(self, sid: str) -> list[dict]:
        return flatten((r["id"], r["type"], json.loads(r["payload"]), json.loads(r["adapter_data"] or "null"))
                       for r in self._rows("messages", sid))

    def steps(self, sid: str, *, live_step_id: str | None = None) -> tuple[Step, ...]:
        messages: dict[str, list[Message]] = {}
        activities: dict[str, list[Activity]] = {}
        for r in self._rows("messages", sid):
            messages.setdefault(r["step_id"], []).append(Message(r["id"], r["seq"], r["type"],
                                                                 json.loads(r["payload"]), r["created_at"]))
        for r in self._rows("activities", sid):
            activities.setdefault(r["step_id"], []).append(Activity(r["seq"], r["type"], r["after_message"],
                                                                    json.loads(r["payload"])))
        return tuple(Step(r["id"], r["seq"], r["type"],
                          "interrupted" if r["status"] == "running" and r["id"] != live_step_id else r["status"],
                          r["turn_id"], StepUsage(**json.loads(r["usage"])) if r["usage"] else None,
                          r["started_at"], r["finished_at"], tuple(messages.get(r["id"], ())),
                          tuple(activities.get(r["id"], ())))
                     for r in self.db.execute("""SELECT steps.* FROM steps JOIN sessions ON steps.session_id=sessions.id
                                                 WHERE short_id=? ORDER BY steps.seq""", (sid,)))

    def activity(self, sid: str) -> list[tuple[int, dict]]:
        return [(r["after_message"], dict(kind=r["type"], **json.loads(r["payload"])))
                for r in self._rows("activities", sid)]

    def count_messages(self, sid: str) -> int:
        return self.db.execute("""SELECT count(*) FROM messages JOIN steps ON step_id=steps.id
            JOIN sessions ON steps.session_id=sessions.id WHERE short_id=? AND messages.type IN ('user', 'agent', 'output')""",
            (sid,)).fetchone()[0]

    def _import_legacy(self) -> None:
        sessions = self.db.execute("""SELECT id, short_id, created_at, updated_at FROM sessions
            WHERE EXISTS (SELECT 1 FROM legacy_messages WHERE session_id=sessions.id)
               OR EXISTS (SELECT 1 FROM legacy_activity WHERE session_id=sessions.id)""").fetchall()
        for row in sessions:
            step_id = self._insert_step(row["short_id"], "legacy", None)
            for data, timestamp in self.db.execute("SELECT data, created_at FROM legacy_messages WHERE session_id=? ORDER BY id", (row["id"],)):
                # The old format did not track per-message adapter provenance.
                self._record_message(step_id, json.loads(data), timestamp)
            for position, data in self.db.execute("SELECT after_message, data FROM legacy_activity WHERE session_id=? ORDER BY after_message, id", (row["id"],)):
                self._insert_activity(step_id, position, json.loads(data))
            self.db.execute("UPDATE steps SET status='completed', started_at=?, finished_at=? WHERE id=?",
                            (row["created_at"], row["updated_at"], step_id))
        self.db.execute("DROP TABLE legacy_messages")
        self.db.execute("DROP TABLE legacy_activity")
