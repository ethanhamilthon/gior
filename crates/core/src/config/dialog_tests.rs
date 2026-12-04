use crate::types::Event;
use crate::{dialog, events};
use mlua::Lua;
use std::thread::{JoinHandle, spawn};
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};

/// A VM with `tuse`, and a user who answers the next `n` questions with `reply(question)`.
/// The handle gives the questions the user saw.
fn user(n: usize, reply: fn(&Event) -> Option<String>) -> (Lua, JoinHandle<Vec<Event>>) {
    let lua = Lua::new();
    super::super::register(&lua, Default::default()).unwrap();
    let (tx, mut rx): (_, UnboundedReceiver<Event>) = unbounded_channel();
    events::attach(tx);
    let seen = spawn(move || {
        let mut seen = vec![];
        while seen.len() < n {
            let ev = rx.blocking_recv().unwrap();
            if let Event::Pick { id, .. } | Event::Ask { id, .. } = ev {
                dialog::answer(id, matches!(ev, Event::Pick { .. }), reply(&ev));
                seen.push(ev);
            }
        }
        seen
    });
    (lua, seen)
}

fn lock() -> std::sync::MutexGuard<'static, ()> {
    events::TEST_LOCK.lock().unwrap_or_else(|e| e.into_inner())
}

#[test]
fn pick_returns_the_key_of_the_chosen_item() {
    let _g = lock();
    let (lua, seen) = user(1, |_| Some("b".into()));
    let code = r#"return require("tuse").pick(
        {"a", {key = "b", label = "Bee", desc = "second"}, {key = 3}},
        {title = "Letters", prefix = "model"})"#;
    assert_eq!(
        lua.load(code).eval::<Option<String>>().unwrap().as_deref(),
        Some("b")
    );
    let Some(Event::Pick {
        title,
        prefix,
        items,
        ..
    }) = seen.join().unwrap().pop()
    else {
        panic!("no pick event");
    };
    assert_eq!((title.as_str(), prefix.as_str()), ("Letters", "model"));
    let shown: Vec<_> = items
        .iter()
        .map(|i| (&i.key[..], &i.label[..], &i.desc[..]))
        .collect();
    assert_eq!(
        shown,
        [("a", "a", ""), ("b", "Bee", "second"), ("3", "3", "")]
    );
}

#[test]
fn ask_returns_the_text_and_dismissing_returns_nil() {
    let _g = lock();
    let (lua, seen) = user(2, |q| {
        matches!(q, Event::Ask { title, .. } if title == "Name?").then(|| "Ada".into())
    });
    let code = r#"local t = require("tuse")
        return t.ask("Name?", {prefix = "user"}), t.ask("Other?")"#;
    let (name, other) = lua
        .load(code)
        .eval::<(Option<String>, Option<String>)>()
        .unwrap();
    assert_eq!((name.as_deref(), other), (Some("Ada"), None));
    let seen = seen.join().unwrap();
    assert!(matches!(&seen[0], Event::Ask { prefix, .. } if prefix == "user"));
    assert!(matches!(&seen[1], Event::Ask { prefix, .. } if prefix == "ask"));
}

#[test]
fn bad_calls_are_errors_and_an_empty_list_asks_nothing() {
    let lua = Lua::new();
    super::super::register(&lua, Default::default()).unwrap();
    for bad in [
        r#"t.pick({{desc = "no key"}})"#,
        r#"t.pick({"a", true})"#,
        r#"t.pick({"a"}, {nope = 1})"#,
        r#"t.ask("x", {title = "y"})"#,
        r#"t.pick = 1"#,
    ] {
        let code = format!(r#"local t = require("tuse"); {bad}"#);
        assert!(lua.load(&code).exec().is_err(), "{bad}");
    }
    let empty = r#"return require("tuse").pick({})"#;
    assert_eq!(lua.load(empty).eval::<Option<String>>().unwrap(), None);
}
