//! `t.pick(items, opts)` and `t.ask(title, opts)`: ask the user through the client and
//! return the answer (nil if dismissed). The Lua code blocks meanwhile (see `dialog`).

use super::proxy::{err, text};
use crate::dialog;
use crate::tools::RunCtx;
use crate::types::{Event, PickItem};
use mlua::{Function, Lua, Table, Value};

/// A key or label written as a string or a number.
fn scalar(v: Value) -> Option<String> {
    match v {
        Value::String(s) => s.to_str().ok().map(|s| s.to_string()),
        Value::Integer(n) => Some(n.to_string()),
        Value::Number(n) => Some(n.to_string()),
        _ => None,
    }
}

/// `"key"` or `{key = "key", label = "Shown", desc = "More"}`.
fn item(n: usize, v: Value) -> mlua::Result<PickItem> {
    let (key, label, desc) = match v {
        Value::Table(t) => {
            let key = scalar(t.get("key")?)
                .ok_or_else(|| err(format!("t.pick: item {n} needs a key")))?;
            (key, t.get("label")?, t.get("desc")?)
        }
        v => match scalar(v) {
            Some(key) => (key, None, None),
            None => return Err(err(format!("t.pick: item {n} must be a string or a table"))),
        },
    };
    let label: Option<String> = label;
    let desc: Option<String> = desc;
    Ok(PickItem {
        label: label.unwrap_or_else(|| key.clone()),
        desc: desc.unwrap_or_default(),
        key,
    })
}

/// Check `opts` has only `allowed` keys; give its `prefix` (a prefix name for the client).
fn prefix(opts: &Table, allowed: &[&str], default: &str) -> mlua::Result<String> {
    for pair in opts.pairs::<String, Value>() {
        let key = pair?.0;
        if !allowed.contains(&key.as_str()) {
            return Err(err(format!(
                "unknown option {key:?} (known: {})",
                allowed.join(", ")
            )));
        }
    }
    let name = opts.get::<Option<String>>("prefix")?;
    Ok(name.unwrap_or_else(|| default.into()))
}

fn reply(lua: &Lua, answer: Result<Option<String>, String>) -> mlua::Result<Value> {
    text(lua, answer.map_err(err)?)
}

/// `t.pick(items, {title = ..., prefix = ...})`: the chosen item's key.
pub(super) fn pick(lua: &Lua, ctx: RunCtx) -> mlua::Result<Function> {
    lua.create_function(move |lua, (items, opts): (Table, Option<Table>)| {
        let items = items.sequence_values::<Value>();
        let items = items.enumerate().map(|(i, v)| item(i + 1, v?));
        let items = items.collect::<mlua::Result<Vec<_>>>()?;
        let opts = opts.unwrap_or(lua.create_table()?);
        let prefix = prefix(&opts, &["title", "prefix"], "pick")?;
        let title = opts
            .get::<Option<String>>("title")?
            .unwrap_or("Pick".into());
        if items.is_empty() {
            return Ok(Value::Nil);
        }
        let event = |id| Event::Pick {
            id,
            title,
            prefix,
            items,
        };
        reply(lua, dialog::ask(&ctx, event))
    })
}

/// `t.ask(title, {prefix = ...})`: the text the user typed.
pub(super) fn ask(lua: &Lua, ctx: RunCtx) -> mlua::Result<Function> {
    lua.create_function(move |lua, (title, opts): (String, Option<Table>)| {
        let opts = opts.unwrap_or(lua.create_table()?);
        let prefix = prefix(&opts, &["prefix"], "ask")?;
        reply(
            lua,
            dialog::ask(&ctx, |id| Event::Ask { id, title, prefix }),
        )
    })
}

#[cfg(test)]
#[path = "dialog_tests.rs"]
mod tests;
