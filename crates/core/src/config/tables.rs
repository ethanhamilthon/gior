//! `t.complete`, `t.command`, `t.provider` and `t.define`: reactive tables over the
//! completes, the commands (each reads as a function that runs it), the providers in the
//! store and the agent's globals; `t.host` is a read-only view of the helpers.

use super::proxy::{err, proxy, string, text};
use crate::store::Store;
use crate::{commands, completes, define, settings};
use mlua::{Function, Lua, LuaSerdeExt, Table, Value};

/// `t.complete.name = "text"`.
pub(super) fn complete(lua: &Lua) -> mlua::Result<Table> {
    let get = |lua: &Lua, name: &str| text(lua, completes::get(name));
    let set = |_: &Lua, name: &str, v: Value| match v {
        Value::Nil => completes::set(name, None),
        v => completes::set(name, Some(string(v, &format!("t.complete.{name}"))?)),
    };
    proxy(lua, get, set)
}

/// `t.provider.name = {base_url = ..., api_key = ..., protocol = ..., headers = {...}}`
/// adds or replaces a provider in the store, nil removes it; reading gives it back.
pub(super) fn provider(lua: &Lua) -> mlua::Result<Table> {
    let get = |lua: &Lua, name: &str| match Store::configured()
        .and_then(|s| s.provider(name))
        .map_err(err)?
    {
        Some(p) => lua.to_value(&p),
        None => Ok(Value::Nil),
    };
    let set = |lua: &Lua, name: &str, v: Value| {
        let store = Store::configured().map_err(err)?;
        let res = match v {
            Value::Nil => store.remove_provider(name),
            Value::Table(_) => settings::parse_provider(name, &lua.from_value(v)?)
                .and_then(|p| store.add_provider(&p)),
            _ => return Err(err(format!("t.provider.{name} must be a table or nil"))),
        };
        res.map_err(|e| err(format!("t.provider.{name}: {e}")))
    };
    proxy(lua, get, set)
}

/// `t.command.name = function(args) ... end` or `{run = function, desc = "...", arg = "..."}`.
pub(super) fn command(lua: &Lua) -> mlua::Result<Table> {
    // Any command reads as a function that runs it as if typed: `t.command.new()`.
    let get = |lua: &Lua, name: &str| {
        if !commands::exists(name) {
            return Ok(Value::Nil);
        }
        let name = name.to_string();
        let call = move |lua: &Lua, args: Value| {
            let args = lua.from_value::<serde_json::Value>(args)?;
            commands::call(&name, args).map_err(err)
        };
        Ok(Value::Function(lua.create_function(call)?))
    };
    let set = |lua: &Lua, name: &str, v: Value| match v {
        Value::Nil => commands::remove(name),
        Value::Function(f) => {
            let arg = param(lua, &f)?;
            commands::register(lua, name.into(), f, None, arg)
        }
        Value::Table(t) => {
            let (run, desc): (Function, Option<String>) = (t.get("run")?, t.get("desc")?);
            let arg = match t.get("arg")? {
                Some(arg) => Some(arg),
                None => param(lua, &run)?,
            };
            commands::register(lua, name.into(), run, desc, arg)
        }
        _ => Err(err(format!(
            "t.command.{name} must be a function or {{run = function, desc = text, arg = name}}"
        ))),
    };
    proxy(lua, get, set)
}

/// The name of `f`'s first parameter, if it has one.
fn param(vm: &Lua, f: &Function) -> mlua::Result<Option<String>> {
    if f.info().num_params == 0 {
        return Ok(None);
    }
    // SAFETY: only Lua C API calls that cannot raise errors on the pushed function.
    unsafe {
        vm.exec_raw(f.clone(), |state| {
            let p = mlua::ffi::lua_getlocal(state, std::ptr::null(), 1);
            mlua::ffi::lua_settop(state, 0);
            if !p.is_null() {
                mlua::ffi::lua_pushstring(state, p);
            }
        })
    }
}

/// `t.define.name = value` or `t.define.os.execute = fn`: globals of the agent VMs.
/// Reading gives the defined value; tables (and any top-level name) stay reactive.
pub(super) fn define(lua: &Lua, path: Vec<String>) -> mlua::Result<Table> {
    let p = path.clone();
    let get = move |lua: &Lua, k: &str| {
        let path = [p.clone(), vec![k.into()]].concat();
        match define::get(lua, &path)? {
            Some(Value::Table(_)) => Ok(Value::Table(define(lua, path)?)),
            None if p.is_empty() => Ok(Value::Table(define(lua, path)?)),
            v => Ok(v.unwrap_or(Value::Nil)),
        }
    };
    let set = move |lua: &Lua, k: &str, v: Value| {
        define::set(lua, [path.clone(), vec![k.into()]].concat(), v)
    };
    proxy(lua, get, set)
}

/// A read-only view of `t`, named `name` in errors (`t.host`).
pub(super) fn readonly(lua: &Lua, t: Table, name: String) -> mlua::Result<Table> {
    let n = name.clone();
    let get = move |lua: &Lua, k: &str| match t.raw_get::<Value>(k)? {
        Value::Table(sub) => Ok(Value::Table(readonly(lua, sub, format!("{n}.{k}"))?)),
        v => Ok(v),
    };
    let set = move |_: &Lua, k: &str, _: Value| Err(err(format!("{name}.{k} is read-only")));
    proxy(lua, get, set)
}
