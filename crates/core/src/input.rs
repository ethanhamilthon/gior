//! The prompt draft shared with the client: `t.input` reads and writes it. The client
//! reports every change (`Request::Draft`); a write from Lua goes out as `Event::Input`.
//! Like prompts, the draft holds completes in raw form (`\comp\name[===[text]===]`);
//! turning them into `#name` is up to the client.

use crate::events;
use crate::types::Event;
use std::sync::Mutex;

static DRAFT: Mutex<String> = Mutex::new(String::new());

fn draft() -> std::sync::MutexGuard<'static, String> {
    DRAFT.lock().unwrap_or_else(|e| e.into_inner())
}

/// The current draft.
pub fn get() -> String {
    draft().clone()
}

/// The client's draft changed.
pub fn report(text: String) {
    *draft() = text;
}

/// Lua wrote the draft: keep it and tell the client.
pub fn set(text: String) {
    events::send(Event::Input { text: text.clone() });
    *draft() = text;
}

/// The client is connected: send a draft written before (by the user config).
pub fn attach() {
    let text = get();
    if !text.is_empty() {
        events::send(Event::Input { text });
    }
}
