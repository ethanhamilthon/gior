//! `t.session`: called, it gives a table of the current session (`session::KEYS`); its
//! fields read the same. It is read-only: the model switches with `t.command.models{...}`.

use super::proxy::{err, proxy, unknown};
use crate::session::{self, KEYS};
use mlua::{Lua, LuaSerdeExt, Table, Value, serde::SerializeOptions};

/// Field `k` as Lua; JSON nulls (an unsaved session's `updated_at`) become nil.
fn field(lua: &Lua, k: &str) -> mlua::Result<Value> {
    let opts = SerializeOptions::new().serialize_unit_to_null(false);
    lua.to_value_with(&session::get(k), opts)
}

pub(super) fn table(lua: &Lua) -> mlua::Result<Table> {
    let get = |lua: &Lua, k: &str| match KEYS.contains(&k) {
        true => field(lua, k),
        false => Err(unknown("t.session.", k)),
    };
    let set = |_: &Lua, k: &str, _: Value| {
        let hint = match k {
            "provider" | "model" | "effort" => ": switch the model with t.command.models{...}",
            _ => "",
        };
        Err(err(format!("t.session.{k} is read-only{hint}")))
    };
    let t = proxy(lua, get, set)?;
    let call = lua.create_function(|lua, _: Value| {
        let out = lua.create_table()?;
        for k in KEYS {
            out.set(k, field(lua, k)?)?;
        }
        Ok(out)
    })?;
    t.metatable()
        .expect("proxy has a metatable")
        .set("__call", call)?;
    Ok(t)
}

#[cfg(test)]
#[path = "session_tests.rs"]
mod tests;
