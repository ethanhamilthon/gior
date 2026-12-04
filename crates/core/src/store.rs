//! SQLite session log: one row per session and an append-only list of events
//! (user messages, agent messages, tool calls) for each session, plus the latest
//! full snapshot of each session so it can be resumed. Also the providers added with
//! `/providers` and settings like the default model (`settings.rs`).

use crate::types::{Session, SessionInfo};
use anyhow::Result;
use rusqlite::{Connection, params};
use serde_json::Value;
use std::sync::Mutex;

const SCHEMA: &str = "
PRAGMA journal_mode=WAL;
PRAGMA busy_timeout=5000;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS sessions (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at TEXT NOT NULL,
	cwd        TEXT NOT NULL,
	model      TEXT NOT NULL,
	effort     TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS events (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id INTEGER NOT NULL REFERENCES sessions(id),
	created_at TEXT NOT NULL,
	kind       TEXT NOT NULL,
	data       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS events_session ON events(session_id, id);
CREATE TABLE IF NOT EXISTS providers (
	name     TEXT PRIMARY KEY,
	base_url TEXT NOT NULL,
	api_key  TEXT NOT NULL,
	protocol TEXT NOT NULL DEFAULT 'openai',
	headers  TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS snapshots (
	session_id INTEGER PRIMARY KEY REFERENCES sessions(id),
	updated_at TEXT NOT NULL,
	title      TEXT NOT NULL,
	data       TEXT NOT NULL
);
";

/// Add the provider columns that older stores lack.
fn migrate(conn: &Connection) -> Result<()> {
    let mut q = conn.prepare("SELECT name FROM pragma_table_info('providers')")?;
    let cols: Vec<String> = q.query_map([], |r| r.get(0))?.collect::<Result<_, _>>()?;
    for (col, default) in [("protocol", "'openai'"), ("headers", "'{}'")] {
        if !cols.iter().any(|c| c == col) {
            let sql =
                format!("ALTER TABLE providers ADD COLUMN {col} TEXT NOT NULL DEFAULT {default}");
            conn.execute_batch(&sql)?;
        }
    }
    Ok(())
}

const NOW: &str = "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')";

pub struct Store(pub(crate) Mutex<Connection>);

impl Store {
    pub fn open(path: &str) -> Result<Self> {
        if let Some(dir) = std::path::Path::new(path).parent() {
            std::fs::create_dir_all(dir)?;
        }
        let conn = Connection::open(path)?;
        conn.execute_batch(SCHEMA)?;
        migrate(&conn)?;
        Ok(Self(Mutex::new(conn)))
    }

    /// The store the binary runs with (`--db`), for the config VM.
    pub fn configured() -> Result<Self> {
        let path = crate::config::options().db_path;
        Self::open(&path)
    }

    pub fn new_session(&self, cwd: &str, model: &str, effort: &str) -> Result<i64> {
        let conn = self.0.lock().unwrap();
        conn.execute(
            &format!(
                "INSERT INTO sessions (created_at, cwd, model, effort) VALUES ({NOW}, ?, ?, ?)"
            ),
            params![cwd, model, effort],
        )?;
        Ok(conn.last_insert_rowid())
    }

    pub fn log(&self, session_id: i64, kind: &str, data: Value) -> Result<()> {
        self.0.lock().unwrap().execute(
            &format!(
                "INSERT INTO events (session_id, created_at, kind, data) VALUES (?, {NOW}, ?, ?)"
            ),
            params![session_id, kind, data.to_string()],
        )?;
        Ok(())
    }

    /// Save the full session state, replacing the previous snapshot.
    pub fn save(&self, session_id: i64, title: &str, session: &Session) -> Result<()> {
        self.0.lock().unwrap().execute(
            &format!("INSERT OR REPLACE INTO snapshots VALUES (?, {NOW}, ?, ?)"),
            params![session_id, title, serde_json::to_string(session)?],
        )?;
        Ok(())
    }

    /// Resumable sessions in `cwd`, most recent first (local time for display).
    pub fn sessions(&self, cwd: &str, except: i64) -> Result<Vec<SessionInfo>> {
        let conn = self.0.lock().unwrap();
        let mut q = conn.prepare(
            "SELECT s.id, strftime('%Y-%m-%d %H:%M', n.updated_at, 'localtime'), n.title
             FROM snapshots n JOIN sessions s ON s.id = n.session_id
             WHERE s.cwd = ? AND s.id != ? ORDER BY n.updated_at DESC LIMIT 50",
        )?;
        let rows = q.query_map(params![cwd, except], |r| {
            Ok(SessionInfo {
                id: r.get(0)?,
                updated_at: r.get(1)?,
                title: r.get(2)?,
            })
        })?;
        Ok(rows.collect::<Result<_, _>>()?)
    }

    /// When session `id` was created and last saved (UTC, ISO 8601).
    pub fn times(&self, id: i64) -> Result<[Option<String>; 2]> {
        let q = "SELECT s.created_at, n.updated_at FROM sessions s
            LEFT JOIN snapshots n ON n.session_id = s.id WHERE s.id = ?";
        let conn = self.0.lock().unwrap();
        Ok(conn.query_row(q, [id], |r| Ok([r.get(0)?, r.get(1)?]))?)
    }

    pub fn load(&self, session_id: i64) -> Result<Session> {
        let data: String = self.0.lock().unwrap().query_row(
            "SELECT data FROM snapshots WHERE session_id = ?",
            [session_id],
            |r| r.get(0),
        )?;
        Ok(serde_json::from_str(&data)?)
    }
}
