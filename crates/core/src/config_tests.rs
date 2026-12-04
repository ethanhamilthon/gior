//! Tests for the reactive `tuse` Lua module: system prompt, commands and completes.

use crate::{commands, completes};
use mlua::Lua;
use serde_json::json;

fn vm() -> Lua {
    let lua = Lua::new();
    super::register(&lua, Default::default()).unwrap();
    lua
}

fn run(lua: &Lua, code: &str) -> mlua::Result<()> {
    lua.load(code).exec()
}

#[test]
fn system_prompt_is_assignable() {
    let lua = vm();
    let base = super::system_prompt();
    let code = r#"local t = require("tuse"); t.system = t.system .. "\nEXTRA""#;
    run(&lua, code).unwrap();
    assert_eq!(super::system_prompt(), format!("{base}\nEXTRA"));
    for bad in [
        r#"t.system = 5"#,
        r#"t.nope = "x""#,
        r#"t.client = {}"#,
        r#"local _ = t.nope"#,
    ] {
        let code = format!(r#"local t = require("tuse"); {bad}"#);
        assert!(run(&lua, &code).is_err(), "{bad}");
    }
    *super::SYSTEM.lock().unwrap() = base;
}

#[test]
fn config_file_outlives_its_vm() {
    let f = std::env::temp_dir().join(format!("tuse-init-{}.lua", std::process::id()));
    let code = r#"local t = require("tuse")
        t.command.late = function(args) return "got " .. args end
        t.complete.late_snip = " text \n""#;
    std::fs::write(&f, code).unwrap();
    super::load(&super::vm().unwrap(), &f).unwrap();
    std::fs::remove_file(&f).ok();
    assert_eq!(
        commands::run("late", &json!("x")).unwrap().as_deref(),
        Some("got x")
    );
    assert_eq!(completes::get("late_snip").as_deref(), Some("text"));
}

#[test]
fn custom_commands() {
    let lua = vm();
    let t = r#"local t = require("tuse")
        t.command.hello = {run = function(args) return "say hi to " .. args end, desc = "Greet"}
        t.command.noop = function() end
        t.command.named = {run = function(x) end, arg = "Path"}
        t.command.gone = function() end
        t.command.gone = nil
        assert(t.command.noop and not t.command.gone and t.command.new and t.command.quit)"#;
    run(&lua, t).unwrap();
    let all = commands::list();
    let arg = |n: &str| all.iter().find(|c| c.name == n).unwrap().arg.clone();
    assert_eq!(
        all.iter().find(|c| c.name == "hello").unwrap().desc,
        "Greet"
    );
    assert_eq!(arg("hello").as_deref(), Some("args"));
    assert_eq!((arg("noop"), arg("named").as_deref()), (None, Some("Path")));
    assert!(commands::is_custom("noop") && !commands::is_custom("gone"));
    assert!(!commands::is_custom("new"));
    let hello = commands::run("hello", &json!("bob")).unwrap();
    assert_eq!(hello.as_deref(), Some("say hi to bob"));
    assert_eq!(commands::run("noop", &json!(null)).unwrap(), None);
    let code = r#"require("tuse").command.pair = function(a)
        return a == nil and "none" or a.x .. a.y end"#;
    run(&lua, code).unwrap();
    let pair = commands::run("pair", &json!({"x": "a", "y": 1})).unwrap();
    assert_eq!(pair.as_deref(), Some("a1"));
    assert_eq!(
        commands::run("pair", &json!(null)).unwrap().as_deref(),
        Some("none")
    );
    for bad in [
        r#"t.command.new = function() end"#,
        r#"t.command.quit = nil"#,
        r#"t.command["two words"] = function() end"#,
        r#"t.command.five = 5"#,
        r#"t.command.norun = {desc = "x"}"#,
    ] {
        let code = format!(r#"local t = require("tuse"); {bad}"#);
        assert!(run(&lua, &code).is_err(), "{bad}");
    }
}

#[test]
fn completes_set_get_remove() {
    let lua = vm();
    let t = r#"local t = require("tuse")
        t.complete.greeting = "  hi  "
        t.complete.tmp_snip = "x"
        t.complete.tmp_snip = nil
        assert(t.complete.greeting == "hi" and t.complete.tmp_snip == nil)"#;
    run(&lua, t).unwrap();
    assert_eq!(completes::get("greeting").as_deref(), Some("hi"));
    assert_eq!(completes::get("tmp_snip"), None);
    for bad in [r#"t.complete["bad name"] = "x""#, r#"t.complete.five = 5"#] {
        let code = format!(r#"local t = require("tuse"); {bad}"#);
        assert!(run(&lua, &code).is_err(), "{bad}");
    }
}
#[test]
fn input_is_the_shared_draft_in_raw_form() {
    use crate::types::{Event, comp_raw};
    let _g = crate::events::TEST_LOCK
        .lock()
        .unwrap_or_else(|e| e.into_inner());
    let lua = vm();
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    crate::events::attach(tx);
    crate::input::attach();
    assert!(rx.try_recv().is_err());
    let raw = comp_raw("style", "Keep it small");
    crate::input::report(format!("{raw} fix"));
    let t = r#"local t = require("tuse")
        assert(t.input:find("\\comp\\style[", 1, true) == 1)
        t.input = t.input .. " now""#;
    run(&lua, t).unwrap();
    let want = format!("{raw} fix now");
    assert_eq!(crate::input::get(), want);
    assert!(matches!(rx.try_recv(), Ok(Event::Input { text }) if text == want));
    run(&lua, r#"require("tuse").input = nil"#).unwrap();
    assert_eq!(crate::input::get(), "");
    assert!(matches!(rx.try_recv(), Ok(Event::Input { text }) if text.is_empty()));
    assert!(run(&lua, r#"require("tuse").input = 5"#).is_err());
    assert!(rx.try_recv().is_err());
}

#[test]
fn hooks_get_event_data() {
    let lua = vm();
    let code = r#"local t = require("tuse"); seen = {}
        t.on("user_message", function(e) seen[e.input] = true end)
        assert(not pcall(t.on, "nope", print))"#;
    run(&lua, code).unwrap();
    crate::hooks::emit("user_message", serde_json::json!({"input": "hook-test"}));
    crate::hooks::flush();
    assert!(lua.load("return seen['hook-test']").eval::<bool>().unwrap());
}

#[test]
fn providers_in_the_store() {
    let db = std::env::temp_dir().join(format!("tuse-providers-{}.db", std::process::id()));
    *super::OPTIONS.lock().unwrap() = Some(super::Config {
        db_path: db.display().to_string(),
        ..Default::default()
    });
    let lua = vm();
    let code = r#"local t = require("tuse")
        t.provider.local_ai = {base_url = "http://localhost:8080/v1", headers = {["X-A"] = "1"}}
        t.provider.ant = {base_url = "https://api.anthropic.com/v1", api_key = "k", protocol = "anthropic"}
        assert(t.provider.local_ai.base_url == "http://localhost:8080/v1")
        assert(t.provider.local_ai.headers["X-A"] == "1" and t.provider.ant.protocol == "anthropic")
        t.provider.ant = nil
        assert(t.provider.ant == nil)
        assert(not pcall(function() t.provider.bad = {base_url = "ftp://x"} end))
        assert(not pcall(function() t.provider.bad = {base_url = "http://x", protocol = "grpc"} end))
        assert(not pcall(function() t.provider.bad = "http://x" end))"#;
    let res = run(&lua, code);
    let names: Vec<String> = crate::store::Store::open(db.to_str().unwrap())
        .unwrap()
        .providers()
        .unwrap()
        .into_iter()
        .map(|p| p.name)
        .collect();
    std::fs::remove_file(&db).ok();
    res.unwrap();
    assert_eq!(names, ["local_ai"]);
}
