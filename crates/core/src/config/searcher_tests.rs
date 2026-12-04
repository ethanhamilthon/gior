//! Tests for `require` relative to the calling file.

use mlua::Lua;
use std::path::{Path, PathBuf};

/// A fresh folder with `files` (path, code) in it.
fn tree(tag: &str, files: &[(&str, &str)]) -> PathBuf {
    let dir = std::env::temp_dir().join(format!("tuse-req-{tag}-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    for (path, code) in files {
        let p = dir.join(path);
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, code).unwrap();
    }
    dir
}

fn eval(dir: &Path, code: &str) -> mlua::Result<String> {
    let lua = Lua::new();
    super::register(&lua).unwrap();
    let main = dir.join("init.lua");
    lua.load(code)
        .set_name(format!("@{}", main.display()))
        .eval()
}

#[test]
fn finds_neighbours_at_any_depth() {
    let dir = tree(
        "depth",
        &[
            ("foo.lua", r#"return "foo""#),
            ("sub/a.lua", r#"return "a+" .. require("b")"#),
            ("sub/b/init.lua", r#"return "b""#),
        ],
    );
    assert_eq!(eval(&dir, r#"return require("foo")"#).unwrap(), "foo");
    assert_eq!(eval(&dir, r#"return require("sub.a")"#).unwrap(), "a+b");
}

#[test]
fn missing_module_names_the_caller() {
    let dir = tree("missing", &[]);
    let e = eval(&dir, r#"return require("nope")"#)
        .unwrap_err()
        .to_string();
    assert!(e.contains("'nope/init.lua' near"), "{e}");
}
