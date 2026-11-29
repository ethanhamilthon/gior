mod common;
use common::Reply;
use std::sync::Mutex;
use std::time::Duration;

use tuse_core::{Event, Mode, Options, Session, Start, UserInput};

static ENV: Mutex<()> = Mutex::new(());

#[test]
fn lifecycle_order_and_stopped_reply() {
    let _env = ENV.lock().unwrap_or_else(|e| e.into_inner());
    let addr = common::provider(vec![Reply::Stall("partial")]);
    let (dir, cfg) = common::setup(
        "hooks",
        &addr,
        r#"
        hook = (function()
            local function run(e)
                local t = require('tuse')
                local s = t.session.get()
                assert(s.history[1].role == 'system')
                local n = 0
                for _ in pairs(e) do n = n + 1 end
                assert(n == (e.event == 'agent_message' and 2 or 1))
                if e.event == 'process_start' then marker = true end
                if e.event == 'session_resumed' then assert(marker == nil) end
                local f = assert(io.open(s.cwd .. '/events', 'a'))
                f:write(e.event, '\n'); f:close()
            end
            return {
                config_load = run, process_start = run, session_created = run,
                session_resumed = run, session_close = run, process_end = run,
                user_message = run, turn_stopped = run, agent_message = run,
            }
        end)(),
    "#,
    );
    let s = Session::open({
        unsafe {
            std::env::set_var("TUSE_GLOBAL_CONFIG", cfg.clone());
        }
        Options {
            cwd: dir.clone(),
            mode: Mode::Json,
            resume: None,
            start: Start::Launch,
            flags: Default::default(),
        }
    })
    .unwrap();
    let fresh = s.switch(None).unwrap();
    let rx = fresh.subscribe();
    fresh.submit(UserInput::text("go"));
    loop {
        if matches!(
            rx.recv_timeout(Duration::from_secs(5)).unwrap(),
            Event::Text(_)
        ) {
            break;
        }
    }
    fresh.cancel();
    assert!(fresh.history().iter().any(|r| r.role == "agent"
        && r.fields["cancelled"] == true
        && r.fields["text"] == "partial"));
    let resumed = fresh.switch(Some(s.id.clone())).unwrap();
    resumed.close();
    let log = std::fs::read_to_string(dir.join("events")).unwrap();
    let life: Vec<_> = log
        .lines()
        .filter(|e| !matches!(*e, "user_message" | "agent_message" | "turn_stopped"))
        .collect();
    assert_eq!(
        life,
        [
            "config_load",
            "process_start",
            "session_created",
            "session_close",
            "config_load",
            "session_created",
            "session_close",
            "config_load",
            "session_resumed",
            "process_end"
        ]
    );
    assert!(log.contains("user_message\nagent_message\nturn_stopped\n"));
    common::cleanup(&dir);
}
#[test]
fn input_change_reports_committed_lua_and_tui_edits() {
    let _env = ENV.lock().unwrap_or_else(|e| e.into_inner());
    let addr = common::provider(vec![]);
    let (dir, cfg) = common::setup(
        "draft-hook",
        &addr,
        r#"
        hook = { input_change = function(e)
            local t = require("tuse")
            assert(e.event == "input_change")
            t.fs.append("changes", e.source .. ":" .. e.input .. "\n")
        end },
        commands = { draft = function()
            local t = require("tuse")
            assert(not pcall(t.session.set, {input="bad", title=""}))
            assert(t.session.get().input == "initial")
            t.session.set{input = [[Review \file{notes.txt}]]}
            assert(t.session.get().input == [[Review \file{notes.txt}]])
            t.session.set{input = t.session.get().input}
        end },
    "#,
    );
    unsafe {
        std::env::set_var("TUSE_GLOBAL_CONFIG", cfg);
    }
    let s = Session::open(Options {
        cwd: dir.clone(),
        mode: Mode::Tui,
        resume: None,
        start: Start::Launch,
        flags: Default::default(),
    })
    .unwrap();
    assert!(s.edit_input("", "initial").unwrap());
    assert!(!s.edit_input("", "stale").unwrap());
    let rx = s.subscribe();
    s.run_command("test:draft", &[]).unwrap();
    let deadline = std::time::Instant::now() + Duration::from_secs(5);
    let changes = loop {
        let changes = std::fs::read_to_string(dir.join("changes")).unwrap_or_default();
        if changes.lines().count() >= 2 {
            break changes;
        }
        assert!(std::time::Instant::now() < deadline, "{changes:?}");
        std::thread::sleep(Duration::from_millis(10));
    };
    assert_eq!(changes, "tui:initial\nlua:Review \\file{notes.txt}\n");
    assert_eq!(s.input(), r"Review \file{notes.txt}");
    assert!(
        !s.records()
            .iter()
            .any(|r| matches!(r, tuse_core::Record::User { .. }))
    );
    s.close();
    assert_eq!(
        std::fs::read_to_string(dir.join("changes")).unwrap(),
        changes
    );
    assert_eq!(
        rx.try_iter()
            .filter(|e| matches!(e, Event::InputChanged))
            .count(),
        2
    );
    common::cleanup(&dir);
}
