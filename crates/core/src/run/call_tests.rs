//! The `lua_start` and `lua_end` hooks around a `lua` tool call.

use crate::types::ToolCall;
use crate::{api::Client, state::Core, store::Store};
use mlua::Lua;
use std::sync::Arc;

#[tokio::test]
async fn lua_hooks_see_the_code_and_the_output() {
    let lua = Lua::new();
    crate::config::register(&lua, Default::default()).unwrap();
    let code = r#"local t = require("tuse"); calls = {}
        t.on("lua_start", function(e) table.insert(calls, "start " .. e.code) end)
        t.on("lua_end", function(e)
            table.insert(calls, ("end %s|%s|%s|%s"):format(e.code, e.output, e.is_error,
                math.type(e.ms)))
        end)"#;
    lua.load(code).exec().unwrap();
    let (tx, _rx) = tokio::sync::mpsc::unbounded_channel();
    let core = Core {
        store: Arc::new(Store::open(":memory:").unwrap()),
        client: Arc::new(Client::new(vec![])),
        inbox: Arc::default(),
        tx,
    };
    let run = core.new_run(None, "new").unwrap();
    for code in ["print('hi')", "error('boom', 0)"] {
        let call = ToolCall {
            id: "1".into(),
            name: "lua".into(),
            args: serde_json::json!({ "code": code }).to_string(),
            input: None,
        };
        run.call_tool(&call).await;
    }
    tokio::task::spawn_blocking(crate::hooks::flush)
        .await
        .unwrap();
    let calls: Vec<String> = lua.load("return calls").eval().unwrap();
    assert_eq!(calls.len(), 4, "{calls:?}");
    assert_eq!(calls[0], "start print('hi')");
    assert!(calls[1].starts_with("end print('hi')|hi\n") && calls[1].ends_with("|false|integer"));
    assert_eq!(calls[2], "start error('boom', 0)");
    assert!(calls[3].contains("|runtime error: boom") && calls[3].ends_with("|true|integer"));
}
