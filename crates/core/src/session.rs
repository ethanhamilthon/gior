//! The current session as the user config sees it (`t.session()`, read-only), and model
//! changes (`/models {...}`) that came while a turn runs: they apply to the idle run; an
//! empty field keeps its value.

use crate::run::Run;
use crate::types::{Message, Session, comp_collapse};
use serde_json::{Value, json};
use std::sync::Mutex;

/// The fields of `t.session()`.
#[rustfmt::skip]
pub const KEYS: [&str; 15] = [
    "id", "cwd", "provider", "model", "effort", "title", "busy", "resumed", "usage",
    "context", "messages", "spawns", "system", "created_at", "updated_at",
];

#[derive(Default)]
struct Info {
    id: i64,
    cwd: String,
    busy: bool,
    resumed: bool,
    times: [Option<String>; 2],
    session: Session,
}

static INFO: Mutex<Option<Info>> = Mutex::new(None);
/// Each deferred change gets its own result when it is applied.
static PENDING: Mutex<Vec<(Value, [String; 3])>> = Mutex::new(Vec::new());

fn with<T>(f: impl FnOnce(&mut Info) -> T) -> T {
    f(INFO.lock().unwrap().get_or_insert_with(Default::default))
}

/// Field `key` of the current session (nil if unknown or unset).
pub fn get(key: &str) -> Value {
    with(|i| {
        let s = &i.session;
        let stats = || crate::context::context(s);
        match key {
            "id" => json!(i.id),
            "cwd" => json!(i.cwd),
            "provider" => json!(s.provider),
            "model" => json!(s.model),
            "effort" => json!(s.effort),
            "title" => json!(title(s).unwrap_or_default()),
            "busy" => json!(i.busy),
            "resumed" => json!(i.resumed),
            "usage" => json!(stats().0),
            "context" => json!(stats().1),
            "messages" => json!(s.messages),
            "spawns" => json!(crate::tools::spawn::ids(i.id, false)),
            "system" => json!(s.messages.iter().find_map(|m| match m {
                Message::System(text) => Some(text),
                _ => None,
            })),
            "created_at" => json!(i.times[0]),
            "updated_at" => json!(i.times[1]),
            _ => Value::Null,
        }
    })
}

/// The session's title: the first line of its first user message, if any.
pub fn title(s: &Session) -> Option<String> {
    let first = s.messages.iter().find_map(|m| match m {
        Message::User(t) => Some(comp_collapse(t)),
        _ => None,
    })?;
    let line = first.lines().next().unwrap_or_default();
    Some(line.chars().take(80).collect())
}

/// A new current session: fresh, or `resumed`. A waiting model change applies to it.
pub fn start(run: &mut Run, resumed: bool) -> anyhow::Result<()> {
    with(|i| i.resumed = resumed);
    idle(run)
}

/// The run is idle (new, or its turn ended): a waiting model change applies.
pub fn idle(run: &mut Run) -> anyhow::Result<()> {
    with(|i| i.busy = false);
    update(run);
    run.apply_pending()
}

/// The current session changed: its messages, its model or its snapshot.
pub fn update(run: &Run) {
    let times = run.store.times(run.session_id).unwrap_or_default();
    let cwd = crate::cwd().unwrap_or_default();
    with(|i| {
        (i.id, i.cwd, i.times) = (run.session_id, cwd, times);
        i.session = run.session.clone();
    });
}

/// A turn started.
pub fn busy() {
    with(|i| i.busy = true);
}

pub fn defer(id: Value, change: [String; 3]) {
    PENDING.lock().unwrap().push((id, change));
}
impl Run {
    pub fn apply_pending(&mut self) -> anyhow::Result<()> {
        let changes = std::mem::take(&mut *PENDING.lock().unwrap());
        for (id, v) in changes {
            let result = self.set_model(v).map(|_| Value::Null);
            self.tx.send(crate::types::Event::result(id, result)).ok();
        }
        Ok(())
    }
}
