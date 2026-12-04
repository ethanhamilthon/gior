//! Tests for the `fs`, `sh` and `docs` Lua helpers.

fn run(code: &str) -> mlua::Result<String> {
    let lua = mlua::Lua::new();
    super::register(&lua, Default::default())?;
    let v: mlua::Value = lua.load(code).eval()?;
    v.to_string()
}

#[test]
fn fs_roundtrip() {
    let d = std::env::temp_dir().join(format!("tuse-test-{}", std::process::id()));
    let p = d.join("a/b.txt").display().to_string();
    let code = format!(
        r#"
        local p = "{p}"
        assert(fs.write(p, "one\ntwo\nthree\n"):find("created"))
        assert(fs.edit(p, "two", "TWO"):find("+TWO"))
        assert(not pcall(fs.edit, p, "nope", "x"))
        fs.append(p, "four\n")
        assert(fs.read(p) == "one\nTWO\nthree\nfour\n")
        assert(fs.read(p, {{lines=true, offset=2, limit=1}}):find("continue with offset=3"))
        local g = fs.grep("t[hw]", {{path="{d}", ignore_case=true}})
        assert(select(2, g:gsub("\n", "")) == 1, g)
        assert(fs.delete(p):find("deleted"))
        return "ok"
    "#,
        d = d.display()
    );
    let r = run(&code);
    std::fs::remove_dir_all(&d).ok();
    assert_eq!(r.unwrap(), "ok");
}

#[test]
fn docs_lists_and_reads_topics() {
    let code = r#"
        assert(docs():find("- hooks: Hooks on session events"))
        assert(docs("vm"):find("t.paths.config", 1, true))
        local ok, e = pcall(docs, "nope")
        assert(not ok and tostring(e):find("unknown topic"))
        return "ok"
    "#;
    assert_eq!(run(code).unwrap(), "ok");
}

#[test]
fn sh_works() {
    assert_eq!(
        run(r#"return sh("echo hi; echo err >&2").out"#).unwrap(),
        "hi\nerr\n"
    );
    assert_eq!(run(r#"return #sh("printf 'a\nb'"):lines()"#).unwrap(), "2");
    assert_eq!(
        run(r#"return tostring(sh("exit 3"))"#).unwrap(),
        "\n[exit code 3]"
    );
    assert_eq!(
        run(r#"local r = sh("sleep 5", {timeout=0.2}); return tostring(r.timed_out)"#).unwrap(),
        "true"
    );
    assert_eq!(
        run(r#"return sh("echo $X", {env={X="y"}, cwd="/"}).out"#).unwrap(),
        "y\n"
    );
}

#[test]
fn read_attaches_images() {
    let p = std::env::temp_dir().join(format!("tuse-img-{}.png", std::process::id()));
    std::fs::write(&p, [137u8, 80, 78, 71]).unwrap();
    let code = format!(r#"return fs.read("{}")"#, p.display());
    // Without the agent's image sink the read fails instead of losing the image.
    assert!(run(&code).is_err());
    let vm = crate::lua::Vm::new(0).unwrap();
    let args = serde_json::json!({ "code": code }).to_string();
    let (out, err, images) = vm.run(&args, &Default::default());
    std::fs::remove_file(&p).ok();
    assert_eq!(err, None);
    assert!(out.contains("image/png, 4 bytes"), "{out}");
    assert_eq!(images, vec!["data:image/png;base64,iVBORw==".to_string()]);
}

#[test]
fn sh_leaves_nothing_behind() {
    let t = std::time::Instant::now();
    let pid = run(r#"return sh("sleep 30 & echo $!").out"#).unwrap();
    assert!(t.elapsed().as_secs() < 5);
    let alive = std::process::Command::new("kill")
        .args(["-0", pid.trim()])
        .status();
    assert!(!alive.unwrap().success(), "sleep {pid} survived");
}

#[test]
fn spawn_runs_in_the_background() {
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    super::spawn::attach(tx);
    let code = r#"
        local id = sh("echo hi; sleep 0.3", {spawn = true})
        assert(spawn.get(id).status == "running" and spawn.get(id).cmd:find("echo hi"))
        local k = sh("sleep 30", {spawn = true})
        assert(spawn.kill(k) and not spawn.kill(k) and spawn.get(k).status == "killed")
        local r = sh("echo part; sleep 0.5; echo rest", {timeout = 0.2})
        assert(r.timed_out and r.out == "part\n" and spawn.get(r.spawn).status == "running")
        sh("sleep 0.8")
        local t = spawn.get(id)
        assert(t.status == "done" and t.stdout == "hi\n" and t.code == 0, t.status)
        assert(spawn.get(r.spawn).stdout == "part\nrest\n")
        return id"#;
    let id = run(code).unwrap();
    let mut got = vec![];
    while let Ok((_, msg)) = rx.try_recv() {
        got.push(msg);
    }
    let want = format!(
        "<spawn id=\"{id}\" cmd=\"echo hi; sleep 0.3\" worked=\"0s\" code=\"0\">\nhi\n</spawn>"
    );
    assert!(got.contains(&want), "{got:?}");
    assert!(got.iter().all(|m| !m.contains("sleep 30")), "{got:?}");
}
