//! Tests for `t.define` and `t.host`: one test, since the definitions are global.

use crate::lua::Vm;
use mlua::Lua;

fn run(vm: &Vm, code: &str) -> (String, Option<String>) {
    let args = serde_json::json!({ "code": code }).to_string();
    let (out, err, _) = vm.run(&args, &Default::default());
    (out, err)
}

#[test]
fn define_reaches_agent_vms_live() {
    let cfg = Lua::new();
    crate::config::register(&cfg, Default::default()).unwrap();
    let t = |code: &str| {
        cfg.load(format!(r#"local t = require("tuse"); {code}"#))
            .exec()
    };
    let agent = Vm::new(0).unwrap();
    assert!(run(&agent,r#"local t=require("tuse"); assert(t.host == nil and t.define == nil and t.paths ~= nil)"#).1.is_none());
    t(
        r#"t.define.mysh = function(cmd) return "ran " .. cmd .. " " .. t.host.sh("echo hi").out end
         t.define.os.execute = function() return "no" end
         t.define.utf8.char = nil
         t.define.lib = {twice = function(x) return {x * 2, n = x} end}"#,
    )
    .unwrap();
    assert_eq!(run(&agent, r#"mysh("ls")"#).0, "ran ls hi\n\n");
    assert_eq!(run(&agent, "os.execute()").0, "no\n");
    assert_eq!(
        run(&agent, "utf8.char == nil and utf8.len ~= nil").0,
        "true\n"
    );
    assert_eq!(
        run(&agent, "local r = lib.twice(3) return r[1], r.n").0,
        "6\n3\n"
    );
    // Changes reach a running VM; removing an entry puts the original back.
    t(r#"t.define.os = nil; t.define.lib.twice = function() return 1 end"#).unwrap();
    assert_eq!(run(&agent, "os, type(utf8.char)").0, "nil\nnil\n");
    t(r#"t.define.utf8 = {}"#).unwrap();
    assert_eq!(run(&agent, "utf8.len").0, "nil\n");
    assert_eq!(run(&agent, "lib.twice()").0, "1\n");
    t("t.define.os = os; t.define.utf8 = utf8").unwrap();
    assert_eq!(
        run(&agent, "type(os.time()), type(utf8.char)").0,
        "number\nfunction\n"
    );
    for bad in [
        "t.define.print = 1",
        "t.host.sh = 1",
        "t.host.fs.read = 1",
        "t.define = {}",
    ] {
        assert!(t(bad).is_err(), "{bad}");
    }
    t("t.define.mysh = nil").unwrap();
    assert_eq!(run(&agent, "mysh").0, "nil\n");
}
