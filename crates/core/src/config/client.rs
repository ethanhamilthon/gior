//! `t.client`: a free table for client settings (`t.client.lines.output = 3`). The core
//! only keeps it as JSON: a client receives it at startup and after every
//! change (`Event::Client`) and decides itself what it means and what the defaults are.
//! Reading a key that is not set gives an empty table, so nested keys can be assigned.

use super::proxy::proxy;
use crate::{events, types::Event};
use mlua::{Lua, LuaSerdeExt, Table, Value};
use serde_json::{Map, Value as Json};
use std::sync::Mutex;

static CLIENT: Mutex<Option<Map<String, Json>>> = Mutex::new(None);

thread_local! { static LOADING: std::cell::Cell<bool> = const { std::cell::Cell::new(false) }; }
pub(crate) fn loading() -> bool {
    LOADING.get()
}
pub(super) fn batch<T>(f: impl FnOnce() -> T) -> T {
    LOADING.set(true);
    let result = f();
    LOADING.set(false);
    result
}
/// The whole table.
pub fn get() -> Json {
    Json::Object(CLIENT.lock().unwrap().clone().unwrap_or_default())
}

/// Forget the whole table (`/reload`).
pub fn reset() {
    *CLIENT.lock().unwrap() = None;
}

fn lookup(path: &[String]) -> Option<Json> {
    let mut v = get();
    for k in path {
        v = v.get(k)?.clone();
    }
    Some(v)
}

/// Set `path` to `v` (null removes it), creating the tables on the way.
fn store(path: &[String], v: Json) {
    let mut all = CLIENT.lock().unwrap();
    let mut map = all.get_or_insert_default();
    let (last, parents) = path.split_last().expect("empty path");
    for k in parents {
        let slot = map.entry(k.clone()).or_insert(Json::Null);
        if !slot.is_object() {
            *slot = Json::Object(Map::new());
        }
        map = slot.as_object_mut().unwrap();
    }
    match v {
        Json::Null => _ = map.remove(last),
        v => _ = map.insert(last.clone(), v),
    }
}

/// The table at `path` of `t.client`.
pub(super) fn table(lua: &Lua, path: Vec<String>) -> mlua::Result<Table> {
    let p = path.clone();
    let read = move |lua: &Lua, k: &str| {
        let path = [p.clone(), vec![k.into()]].concat();
        match lookup(&path) {
            None | Some(Json::Object(_)) => Ok(Value::Table(table(lua, path)?)),
            Some(v) => lua.to_value(&v),
        }
    };
    let set = move |lua: &Lua, k: &str, v: Value| {
        store(&[path.clone(), vec![k.into()]].concat(), lua.from_value(v)?);
        if !LOADING.get() {
            events::send(Event::Client { config: get() });
        }
        Ok(())
    };
    proxy(lua, read, set)
}

#[cfg(test)]
mod tests {
    #[test]
    fn free_nested_table() {
        // Each change goes to the client: keep it off the channel of other tests.
        let _g = crate::events::TEST_LOCK
            .lock()
            .unwrap_or_else(|e| e.into_inner());
        crate::events::attach(tokio::sync::mpsc::unbounded_channel().0);
        let lua = mlua::Lua::new();
        crate::config::register(&lua, Default::default()).unwrap();
        let code = r##"local t = require("tuse")
            t.client.lines.output = 3
            t.client.prefix.user = {show = "x"}
            t.client.prefix.user.color = "#ffffff"
            t.client.gone = 1
            t.client.gone = nil
            assert(t.client.lines.output == 3 and t.client.prefix.user.show == "x")
            assert(not pcall(function() t.client = {} end))"##;
        lua.load(code).exec().unwrap();
        let want = serde_json::json!({"lines": {"output": 3},
            "prefix": {"user": {"show": "x", "color": "#ffffff"}}});
        assert_eq!(super::get(), want);
    }
}
