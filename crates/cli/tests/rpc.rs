//! Exercise the actual stdio transport, including commands still running on EOF.
use serde_json::{Value, json};
use std::io::Write;
use std::process::{Command, Stdio};

#[test]
fn piped_commands_receive_one_correlated_result_or_error() {
    let dir = std::env::temp_dir().join(format!("tuse-rpc-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    std::fs::write(dir.join("base.lua"), "require('tuse').client.layer='base'").unwrap();
    std::fs::write(dir.join("user.lua"),r#"local t=require('tuse'); assert(t.client.layer=='base'); t.client.layer=t.mode; t.command.check=function() assert(t.paths.db=='store.db'); end"#).unwrap();
    let mut child = Command::new(env!("CARGO_BIN_EXE_tuse"))
        .current_dir(&dir)
        .args([
            "rpc", "--db", "store.db", "--config", "user.lua", "--load", "base.lua", "--mode",
            "editor",
        ])
        .env("TUSE_DB", "ignored.db")
        .env("TUSE_MODE", "ignored")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .spawn()
        .unwrap();
    let mut stdin = child.stdin.take().unwrap();
    for (id, name, action) in [
        ("async", "check", "run"),
        ("ok", "resume", "list"),
        ("bad", "bogus", "run"),
    ] {
        writeln!(stdin,"{}",json!({"jsonrpc":"2.0","id":id,"method":"command","params":{"name":name,"action":action}})).unwrap();
    }
    drop(stdin);
    let out = child.wait_with_output().unwrap();
    assert!(out.status.success());
    let lines: Vec<Value> = String::from_utf8(out.stdout)
        .unwrap()
        .lines()
        .map(|l| serde_json::from_str(l).unwrap())
        .collect();
    let replies: Vec<_> = lines.iter().filter(|l| l.get("id").is_some()).collect();
    assert_eq!(replies.len(), 3, "{lines:?}");
    let reply = |id: &str| *replies.iter().find(|l| l["id"] == id).unwrap();
    assert_eq!(reply("ok")["result"], json!([]));
    assert_eq!(reply("async").get("result"), Some(&Value::Null));
    assert_eq!(reply("bad")["error"]["code"], -32000);
    assert!(
        lines
            .iter()
            .any(|l| l["params"]["config"]["layer"] == "editor")
    );
    assert!(!dir.join("ignored.db").exists());
    std::fs::remove_dir_all(dir).unwrap();
}
