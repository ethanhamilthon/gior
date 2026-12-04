//! The `tuse` Lua module itself: `require("tuse")`, a table whose fields call into Rust
//! (see `config.rs` for the list).

use super::proxy::{err, proxy, string, text, unknown};
use super::{SYSTEM, client, dialog, models, notes, session, system_prompt, tables};
use crate::tools::RunCtx;
use mlua::{Lua, Table, Value};

pub(super) fn module(lua: &Lua, ctx: RunCtx) -> mlua::Result<Table> {
    let meta = super::metadata(lua)?;
    let client = client::table(lua, vec![])?;
    let (complete, session) = (tables::complete(lua)?, session::table(lua)?);
    let (command, provider) = (tables::command(lua)?, tables::provider(lua)?);
    let define = tables::define(lua, vec![])?;
    let host = crate::tools::host(lua, ctx.clone())?;
    let host = tables::readonly(lua, host, "t.host".into())?;
    let (pick, ask) = (dialog::pick(lua, ctx.clone())?, dialog::ask(lua, ctx)?);
    let on = lua.create_function(crate::hooks::on)?;
    let llm = lua.create_function(models::llm)?;
    let models = lua.create_function(models::models)?;
    let [info, error, render] = notes::functions(lua)?;
    let get = move |lua: &Lua, k: &str| match k {
        "mode" | "paths" => meta.get(k),
        "system" => text(lua, Some(system_prompt())),
        "input" => text(lua, Some(crate::input::get())),
        "client" => Ok(Value::Table(client.clone())),
        "complete" => Ok(Value::Table(complete.clone())),
        "session" => Ok(Value::Table(session.clone())),
        "command" => Ok(Value::Table(command.clone())),
        "provider" => Ok(Value::Table(provider.clone())),
        "define" => Ok(Value::Table(define.clone())),
        "host" => Ok(Value::Table(host.clone())),
        "pick" => Ok(Value::Function(pick.clone())),
        "ask" => Ok(Value::Function(ask.clone())),
        "on" => Ok(Value::Function(on.clone())),
        "llm" => Ok(Value::Function(llm.clone())),
        "models" => Ok(Value::Function(models.clone())),
        "info" => Ok(Value::Function(info.clone())),
        "error" => Ok(Value::Function(error.clone())),
        "render" => Ok(Value::Function(render.clone())),
        _ => Err(unknown("t.", k)),
    };
    let set = |_: &Lua, k: &str, v: Value| match k {
        "system" => {
            *SYSTEM.lock().unwrap() = string(v, "t.system")?;
            Ok(())
        }
        "input" => {
            let text = if v.is_nil() {
                String::new()
            } else {
                string(v, "t.input")?
            };
            crate::input::set(text);
            Ok(())
        }
        "pick" | "ask" | "on" | "llm" | "models" | "info" | "error" | "render" => {
            Err(err(format!("t.{k} is a function: call it")))
        }
        "client" | "complete" | "command" | "provider" | "define" | "host" | "session" => {
            Err(err(format!("t.{k} is a table: set its fields instead")))
        }
        _ => Err(unknown("t.", k)),
    };
    proxy(lua, get, set)
}
