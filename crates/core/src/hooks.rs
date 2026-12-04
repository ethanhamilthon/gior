//! `t.on("event", fn)`: Lua hooks the core calls with a table of event data:
//! - `session_start {id, model, effort, provider, cwd, reason}` (`startup`, `new`, `resume`),
//! - `session_end {id, reason}` (`new`, `resume`, `exit`),
//! - `user_message {input}`, `agent_message {text, spawn_list}` (the final answer,
//!   running spawn ids),
//! - `lua_start {code}`, `lua_end {code, output, ms, is_error}` around a `lua` tool call.
//!
//! Hooks run one at a time on their own thread, in order, so they never block the core
//! and may ask the user (`t.pick`, `t.ask`). Errors go to the client.

use crate::{events, types::Event};
use mlua::{Function, Lua, LuaSerdeExt};
use serde_json::Value;
use std::sync::mpsc::{Sender, channel};
use std::sync::{LazyLock, Mutex};

const EVENTS: [&str; 6] = [
    "session_start",
    "session_end",
    "user_message",
    "agent_message",
    "lua_start",
    "lua_end",
];

/// The hooks by event; each keeps the VM that owns its function alive.
static HOOKS: Mutex<Vec<(String, Lua, Function)>> = Mutex::new(Vec::new());

type Job = Box<dyn FnOnce() + Send>;

static QUEUE: LazyLock<Mutex<Sender<Job>>> = LazyLock::new(|| {
    let (tx, rx) = channel::<Job>();
    std::thread::spawn(move || rx.into_iter().for_each(|job| job()));
    Mutex::new(tx)
});

fn queue(job: Job) {
    QUEUE.lock().unwrap().send(job).ok();
}

/// `t.on(event, fn)`: add a hook.
pub fn on(vm: &Lua, (event, f): (String, Function)) -> mlua::Result<()> {
    if !EVENTS.contains(&event.as_str()) {
        let known = EVENTS.join(", ");
        let msg = format!("t.on: unknown event {event:?} (one of {known})");
        return Err(mlua::Error::runtime(msg));
    }
    HOOKS.lock().unwrap().push((event, vm.clone(), f));
    Ok(())
}

/// Call the hooks of `event` with `data`, in the background.
pub fn emit(event: &'static str, data: Value) {
    let all = HOOKS.lock().unwrap();
    let hooks: Vec<_> = all.iter().filter(|h| h.0 == event).cloned().collect();
    drop(all);
    if hooks.is_empty() {
        return;
    }
    queue(Box::new(move || {
        for (_, vm, f) in hooks {
            let res = vm.to_value(&data).and_then(|arg| f.call::<()>(arg));
            if let Err(e) = res {
                let error = format!("t.on {event}: {e}");
                events::send(Event::Error { error });
            }
        }
    }));
}

/// Wait until the hooks emitted so far are done.
pub fn flush() {
    let (tx, rx) = channel();
    queue(Box::new(move || _ = tx.send(())));
    rx.recv().ok();
}

/// Forget every hook (`/reload`).
pub fn reset() {
    HOOKS.lock().unwrap().clear();
}
