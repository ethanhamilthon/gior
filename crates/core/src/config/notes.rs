//! `t.info(text)`, `t.error(text)` and `t.render(markdown, {prefix = ..., pin = ...})`:
//! notes for the user in the current session (`notes.rs`).

use super::proxy::err;
use crate::notes;
use crate::types::Note;
use mlua::{Function, Lua, Table};

/// The `t.info`, `t.error` and `t.render` functions.
pub(super) fn functions(lua: &Lua) -> mlua::Result<[Function; 3]> {
    let info = lua.create_function(|_, text: String| notes::add(Note::Info { text }))?;
    let error = lua.create_function(|_, text: String| notes::add(Note::Error { text }))?;
    let render = lua.create_function(|_, (text, opts): (String, Option<Table>)| {
        let (mut prefix, mut pin) = (None, None);
        for pair in opts.iter().flat_map(|o| o.pairs::<String, String>()) {
            match pair? {
                (k, v) if k == "prefix" => prefix = Some(v),
                (k, v) if k == "pin" => pin = Some(v),
                (k, _) => {
                    return Err(err(format!(
                        "t.render: unknown option {k:?} (known: prefix, pin)"
                    )));
                }
            }
        }
        notes::add(Note::Render { text, prefix, pin })
    })?;
    Ok([info, error, render])
}
