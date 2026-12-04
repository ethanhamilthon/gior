use crate::Tui;
use crate::modal::Modal;
use crossterm::event::{Event as TermEvent, KeyCode, KeyEvent, KeyModifiers};
use tokio::sync::mpsc::unbounded_channel;
use tuse_core::types::Request;

fn answer(tui: &mut Tui, text: &str) {
    let Some(Modal::Ask(ask)) = tui.modal.as_mut() else {
        panic!("no question is open");
    };
    ask.editor.set(text.into());
    tui.ask_submit();
}

#[test]
fn provider_asks_four_questions_then_sends() {
    let (tx, mut rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    tui.form_start(None);
    for bad in ["", "two words"] {
        answer(&mut tui, bad);
        assert!(tui.asking() && rx.try_recv().is_err());
    }
    for text in ["http://x", "key", "name", "anthropic"] {
        assert!(tui.asking());
        answer(&mut tui, text);
    }
    assert!(!tui.asking());
    let sent = rx.try_recv();
    assert!(
        matches!(sent, Ok(Request::Command { name, value:args,.. }) if name == "provider" && args == serde_json::json!(
            {"base_url": "http://x", "api_key": "key", "name": "name", "protocol": "anthropic"}))
    );
}

fn with_providers() -> (Tui, tokio::sync::mpsc::UnboundedReceiver<Request>) {
    let (tx, rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    let providers = vec![tuse_core::types::Provider {
        name: "old".into(),
        base_url: "http://old".into(),
        ..Default::default()
    }];
    tui.apply("provider", "list", serde_json::json!(providers))
        .unwrap();
    (tui, rx)
}

#[test]
fn updating_a_provider_skips_the_name_and_keeps_empty_answers() {
    let (mut tui, mut rx) = with_providers();
    assert!(tui.choose(2)); // Update provider
    assert!(tui.choose(0)); // old
    for text in ["http://new", "", ""] {
        assert!(tui.asking() && rx.try_recv().is_err());
        answer(&mut tui, text);
    }
    let want =
        serde_json::json!({"name": "old", "base_url": "http://new", "api_key": "", "protocol": ""});
    let sent = rx.try_recv();
    assert!(
        matches!(&sent, Ok(Request::Command { name, value:args,.. }) if name == "provider" && *args == want),
        "{sent:?}"
    );
}

#[test]
fn removing_a_provider_sends_remove() {
    let (mut tui, mut rx) = with_providers();
    assert!(tui.choose(3)); // Remove provider
    assert!(tui.choose(0));
    let want = serde_json::json!({"name": "old"});
    let sent = rx.try_recv();
    assert!(
        matches!(&sent, Ok(Request::Command { name, value:args,.. }) if name == "provider" && *args == want),
        "{sent:?}"
    );
    assert!(!tui.asking());
}

#[test]
fn listing_providers_prints_them() {
    let (mut tui, mut rx) = with_providers();
    assert!(tui.choose(0));
    assert!(!tui.asking() && rx.try_recv().is_err());
    assert!(
        tui.printed
            .iter()
            .any(|l| l.contains("old") && l.contains("http://old"))
    );
}

#[test]
fn esc_leaves_the_form_and_keeps_the_prompt() {
    let (tx, mut rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    tui.insert("draft");
    tui.form_start(None);
    let esc = TermEvent::Key(KeyEvent::new(KeyCode::Esc, KeyModifiers::NONE));
    assert!(tui.key(esc));
    assert!(!tui.asking() && rx.try_recv().is_err());
    assert_eq!(tui.input.value(), "draft");
}

#[test]
fn a_picked_command_with_an_argument_asks_for_it() {
    let (tx, mut rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    tui.commands = vec![tuse_core::types::Command {
        name: "greet".into(),
        arg: Some("name".into()),
        ..Default::default()
    }];
    tui.run_command("greet".into());
    assert!(tui.asking() && rx.try_recv().is_err());
    answer(&mut tui, "  Bob and Al ");
    let sent = rx.try_recv();
    assert!(
        matches!(&sent, Ok(Request::Command { name, value:args,.. }) if name == "greet" && args == "Bob and Al"),
        "{sent:?}"
    );
    // Typed text is never parsed as a command: it is a prompt.
    tui.input.set("/greet Eve".into());
    tui.submit();
    let sent = rx.try_recv();
    assert!(!tui.asking() && matches!(&sent, Ok(Request::Prompt { text }) if text == "/greet Eve"));
    tui.handle(tuse_core::types::Event::ClientAction {
        name: "quit".into(),
        args: serde_json::Value::Null,
    });
    assert!(tui.quit);
}

#[test]
fn picking_an_effort_switches_the_model_with_models() {
    let (tx, mut rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    tui.modal = Some(crate::modal::Open::efforts("fake", "m1").into());
    assert!(tui.choose(2));
    let want = serde_json::json!({"provider": "fake", "model": "m1", "effort": "high"});
    let sent = rx.try_recv();
    assert!(
        matches!(&sent, Ok(Request::Command { name, value:args,.. }) if name == "model" && *args == want),
        "{sent:?}"
    );
}
