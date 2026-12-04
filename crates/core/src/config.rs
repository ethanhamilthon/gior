//! User config: `init` runs `~/.tuse/init.lua` (or `--config`) and builds the
//! `Config`. Also provides the reactive `tuse` Lua module: `require("tuse")` is a table
//! whose fields call into Rust when read or assigned:
//! - `t.system` is the system prompt (`t.system = t.system .. "more"`),
//! - `t.input` is the prompt draft in the client, with completes in raw form (nil clears),
//! - `t.session()` is the current session (read-only), `t.models()` lists the models,
//! - `t.client` is a free table of client settings (`config/client.rs`),
//! - `t.command.name = fn` adds a custom slash command,
//! - `t.provider.name = {base_url, api_key, protocol}` adds a provider to the store,
//! - `t.complete.name = "text"` adds a complete,
//! - `t.pick(items, opts)` and `t.ask(title, opts)` ask the user and return the answer,
//! - `t.on(event, fn)` adds a hook (`hooks.rs`),
//! - `t.info(text)`, `t.error(text)`, `t.render(markdown, opts)` show notes (`notes.rs`),
//! - `t.define.name = value` (or `t.define.fs.read = fn`) sets a global of the agent VMs;
//!   nil removes it. `t.host` holds the original `fs` and `sh`, read-only.
//!
//! The config VM also gets the `fs`, `sh`, `spawn` and `docs` helpers, so commands can use them, and
//! `require("foo")` finds `foo.lua` or `foo/init.lua` next to the calling file.

use crate::tools::RunCtx;

use mlua::{Lua, Table};
pub use options::{BASE_PROMPT, Config, CoreOptions};
use std::path::Path;
use std::sync::{LazyLock, Mutex};

pub(crate) mod client;
mod dialog;
mod models;
mod module;
mod notes;
mod options;
#[cfg(test)]
mod options_tests;
mod proxy;
mod searcher;
mod session;
mod tables;

/// The system prompt: the base prompt until the user config assigns `t.system`.
static SYSTEM: LazyLock<Mutex<String>> = LazyLock::new(|| Mutex::new(BASE_PROMPT.into()));

/// The system prompt new sessions start with.
pub fn system_prompt() -> String {
    SYSTEM.lock().unwrap().clone()
}

/// Only startup metadata is visible from agent VMs, never config capabilities.
pub(crate) fn metadata(lua: &Lua) -> mlua::Result<Table> {
    let cfg = options();
    let t = lua.create_table()?;
    let paths = lua.create_table()?;
    paths.set("db", cfg.db_path)?;
    paths.set("config", cfg.config_path.map(|p| p.display().to_string()))?;
    t.set("mode", cfg.mode)?;
    t.set("paths", paths)?;
    tables::readonly(lua, t, "t".into())
}
/// Make `require("tuse")` and `require` of files next to the caller available in `lua`.
pub fn register(lua: &Lua, ctx: RunCtx) -> mlua::Result<()> {
    searcher::register(lua)?;
    let loader = lua.create_function(move |lua, ()| module::module(lua, ctx.clone()))?;
    lua.globals()
        .get::<Table>("package")?
        .get::<Table>("preload")?
        .set("tuse", loader)
}

static OPTIONS: Mutex<Option<Config>> = Mutex::new(None);
pub(crate) fn options() -> Config {
    OPTIONS.lock().unwrap().clone().unwrap_or_default()
}

pub fn init(opts: CoreOptions) -> anyhow::Result<Config> {
    let cfg = Config::new(opts)?;
    *OPTIONS.lock().unwrap() = Some(cfg.clone());
    reload()?;
    Ok(cfg)
}

fn scripts(cfg: &Config) -> anyhow::Result<()> {
    client::batch(|| {
        let lua = vm()?;
        if let Some(src) = &cfg.load {
            lua.load(src).set_name("=client").exec()?;
        }
        if let Some(path) = &cfg.config_path {
            load(&lua, path)?;
        }
        Ok(())
    })
}

/// `/reload`: forget what the user config set (commands, completes, hooks, definitions,
/// `t.client`, the system prompt), then run it again.
pub fn reload() -> anyhow::Result<()> {
    crate::commands::reset();
    crate::completes::reset();
    crate::hooks::reset();
    crate::define::reset();
    client::reset();
    *SYSTEM.lock().unwrap() = BASE_PROMPT.into();
    scripts(&options())
}

/// Run the user's config file if it exists.
fn load(lua: &Lua, path: &Path) -> anyhow::Result<()> {
    if path.exists() {
        lua.load(std::fs::read_to_string(path)?)
            .set_name(format!("@{}", path.display()))
            .exec()?;
    }
    Ok(())
}
fn vm() -> anyhow::Result<Lua> {
    let lua = Lua::new();
    let ctx = RunCtx::default();
    register(&lua, ctx.clone())?;
    lua.set_app_data(ctx.clone());
    crate::lua::guard(&lua, ctx.clone());
    crate::tools::register(&lua, ctx)?;
    Ok(lua)
}

#[cfg(test)]
#[path = "config_tests.rs"]
mod tests;
