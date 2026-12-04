//! `require("foo")` next to the file that calls it: `foo.lua` or `foo/init.lua` in the
//! caller's folder (`foo.bar` is `foo/bar.lua`). Runs before the standard `package.path`.

use mlua::{Lua, Table, Value};
use std::path::Path;

/// Put the searcher right after `package.preload`.
pub fn register(lua: &Lua) -> mlua::Result<()> {
    let searchers: Table = lua.globals().get::<Table>("package")?.get("searchers")?;
    searchers.raw_insert(2, lua.create_function(search)?)
}

fn search(lua: &Lua, name: String) -> mlua::Result<Value> {
    // Stack: 0 is this searcher, 1 is `require`, 2 is the code that called it.
    let src = lua.inspect_stack(2, |d| d.source().source.map(|s| s.into_owned()));
    let Some(Some(src)) = src else {
        return Ok(Value::Nil);
    };
    // Only chunks loaded from a file have a `@path` source.
    let Some(file) = src.strip_prefix('@') else {
        return Ok(Value::Nil);
    };
    let dir = Path::new(file).parent().unwrap_or(Path::new("."));
    let rel = name.replace('.', "/");
    for p in [
        dir.join(format!("{rel}.lua")),
        dir.join(&rel).join("init.lua"),
    ] {
        if p.is_file() {
            let code = std::fs::read_to_string(&p)?;
            let chunk = lua.load(code).set_name(format!("@{}", p.display()));
            return Ok(Value::Function(chunk.into_function()?));
        }
    }
    let msg = format!("\n\tno file '{rel}.lua' or '{rel}/init.lua' near '{file}'");
    Ok(Value::String(lua.create_string(msg)?))
}

#[cfg(test)]
#[path = "searcher_tests.rs"]
mod tests;
