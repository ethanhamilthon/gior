//! Tests for `t.session`: reading the current session, which Lua cannot change.

use mlua::Lua;

fn vm() -> Lua {
    let lua = Lua::new();
    crate::config::register(&lua, Default::default()).unwrap();
    lua
}

fn run(lua: &Lua, code: &str) -> mlua::Result<()> {
    lua.load(code).exec()
}

#[test]
fn session_is_read_only() {
    let lua = vm();
    let code = r#"local t = require("tuse")
        local ok, e = pcall(function() t.session.model = "gpt-x" end)
        assert(not ok and tostring(e):find("t.command.models"), tostring(e))
        for _, k in ipairs({"provider", "effort", "id", "title"}) do
            assert(not pcall(function() t.session[k] = "x" end), k)
        end
        assert(not pcall(function() t.session = {} end))
        local s = t.session()
        assert(type(s.id) == "number" and t.session.id == s.id)
        assert(s.busy == false and s.resumed == false and s.title == "" and s.context == 0)
        assert(type(s.usage) == "table" and s.usage.total_tokens == 0)
        assert(type(s.messages) == "table" and type(s.spawns) == "table")
        assert(t.session.updated_at == nil)
        assert(not pcall(function() return t.session.nope end))"#;
    run(&lua, code).unwrap();
}

#[test]
fn model_changes_are_checked() {
    use crate::requests::model_args;
    use serde_json::json;
    let full = model_args(&json!({"provider": "p", "model": "m", "effort": "high"}));
    assert_eq!(full.unwrap(), ["p", "m", "high"]);
    assert_eq!(
        model_args(&json!({"effort": "low"})).unwrap(),
        ["", "", "low"]
    );
    for bad in [
        json!(null),
        json!("gpt"),
        json!({"modle": "x"}),
        json!({"model": 5}),
    ] {
        assert!(model_args(&bad).is_err(), "{bad}");
    }
}
