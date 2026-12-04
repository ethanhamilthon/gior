//! Lua helpers exposed to the agent: `fs.read/write/edit/append/delete/grep`, `sh`,
//! `spawn.list/get/kill` and `docs(topic)`.
//! This module holds the shared utilities and installs the helpers into a Lua VM.

mod docs;
mod fs;
mod grep;
mod image;
mod proc;
mod sh;
pub mod spawn;
#[cfg(test)]
mod tests;

use mlua::{Lua, Table};
use std::sync::{Arc, Mutex};
use std::time::Instant;
use tokio_util::sync::CancellationToken;

/// Images attached by `fs.read` during the current tool call (data URLs). Lives in the
/// agent VM's app data; the config VM has none, so it cannot attach images.
#[derive(Default)]
pub struct Images(pub Vec<String>);

/// Cancellation token and deadline of the currently running tool call.
pub type RunCtx = Arc<Mutex<Option<(CancellationToken, Instant)>>>;

/// Cut a tool output down to `MAX_OUTPUT` bytes, saying how long it was.
pub fn truncate(mut s: String) -> String {
    if s.len() > MAX_OUTPUT {
        let total = s.len();
        s.truncate(s.floor_char_boundary(MAX_OUTPUT));
        s += &format!("\n... [truncated, {total} bytes total]");
    }
    s
}

pub const MAX_OUTPUT: usize = 30_000;

fn err(msg: impl Into<String>) -> mlua::Error {
    mlua::Error::runtime(msg.into())
}

fn opt<T: mlua::FromLua>(o: &Option<Table>, key: &str, default: T) -> mlua::Result<T> {
    match o {
        Some(t) => Ok(t.get::<Option<T>>(key)?.unwrap_or(default)),
        None => Ok(default),
    }
}

/// The host helpers as a table: `{fs = {read = ..., ...}, sh = ..., spawn = ..., docs = ...}`.
pub fn host(lua: &Lua, ctx: RunCtx) -> mlua::Result<Table> {
    let t = lua.create_table()?;
    t.set("read", lua.create_function(fs::read)?)?;
    t.set("write", lua.create_function(fs::write)?)?;
    t.set("append", lua.create_function(fs::append)?)?;
    t.set("delete", lua.create_function(fs::delete)?)?;
    t.set("edit", lua.create_function(fs::edit)?)?;
    t.set("grep", lua.create_function(grep::grep)?)?;
    let host = lua.create_table()?;
    host.set("fs", t)?;
    let sh = move |lua: &Lua, args: (String, Option<Table>)| sh::sh(lua, &ctx, args);
    host.set("sh", lua.create_function(sh)?)?;
    host.set("spawn", spawn::table(lua)?)?;
    host.set("docs", lua.create_function(docs::docs)?)?;
    Ok(host)
}

/// Install the `fs`, `sh`, `spawn` and `docs` globals.
pub fn register(lua: &Lua, ctx: RunCtx) -> mlua::Result<()> {
    let host = host(lua, ctx)?;
    for k in ["fs", "sh", "spawn", "docs"] {
        lua.globals().set(k, host.get::<mlua::Value>(k)?)?;
    }
    Ok(())
}
