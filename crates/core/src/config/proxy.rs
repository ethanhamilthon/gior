//! Reactive tables: a Lua table that stays empty, so every read and write of a key
//! calls into Rust (`t.system = ...`, `t.complete.name = ...`).

use mlua::{Lua, Table, Value};

pub fn err(e: impl ToString) -> mlua::Error {
    mlua::Error::runtime(e.to_string())
}

/// An empty table whose `__index` calls `get(key)` and `__newindex` calls `set(key, value)`.
/// Both always fire, because no key is ever stored in the table itself.
pub fn proxy<G, S>(lua: &Lua, get: G, set: S) -> mlua::Result<Table>
where
    G: Fn(&Lua, &str) -> mlua::Result<Value> + Send + 'static,
    S: Fn(&Lua, &str, Value) -> mlua::Result<()> + Send + 'static,
{
    let meta = lua.create_table()?;
    let index = lua.create_function(move |lua, (_, k): (Table, String)| get(lua, &k))?;
    let newindex =
        lua.create_function(move |lua, (_, k, v): (Table, String, Value)| set(lua, &k, v))?;
    meta.set("__index", index)?;
    meta.set("__newindex", newindex)?;
    let t = lua.create_table()?;
    t.set_metatable(Some(meta))?;
    Ok(t)
}

/// A Lua string, or nil.
pub fn text(lua: &Lua, s: Option<impl AsRef<[u8]>>) -> mlua::Result<Value> {
    Ok(match s {
        Some(s) => Value::String(lua.create_string(s)?),
        None => Value::Nil,
    })
}

/// `v` as a Rust string; `what` names the option in the error.
pub fn string(v: Value, what: &str) -> mlua::Result<String> {
    match v {
        Value::String(s) => Ok(s.to_str()?.to_string()),
        _ => Err(err(format!("{what} must be a string"))),
    }
}

pub fn unknown(path: &str, key: &str) -> mlua::Error {
    err(format!("unknown option {path}{key}"))
}
