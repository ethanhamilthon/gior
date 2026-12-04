use crate::Tui;
use crate::modal::Modal;
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use tuse_core::types::{Complete, Event, Request, comp_expand, comp_raw};

fn tui() -> (Tui, UnboundedReceiver<Request>) {
    let (tx, rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    let (name, text) = ("fix".into(), "Fix it".into());
    tui.completes = vec![Complete { name, text }];
    (tui, rx)
}

fn draft(rx: &mut UnboundedReceiver<Request>) -> Option<String> {
    match rx.try_recv() {
        Ok(Request::Draft { text }) => Some(text),
        _ => None,
    }
}

#[test]
fn changes_are_reported_once_in_raw_form() {
    let (mut tui, mut rx) = tui();
    tui.sync_draft();
    assert_eq!(draft(&mut rx), None);
    tui.insert("#fix and #nope");
    tui.sync_draft();
    tui.sync_draft();
    let raw = format!("{} and #nope", comp_raw("fix", "Fix it"));
    assert_eq!(draft(&mut rx), Some(raw));
    assert_eq!(draft(&mut rx), None);
}

#[test]
fn input_event_takes_a_raw_draft() {
    let (mut tui, mut rx) = tui();
    tui.insert("old");
    tui.sync_draft();
    assert!(draft(&mut rx).is_some());
    let (name, text) = ("new", "Brand new");
    let raw = format!("{}\r\nnow\t", comp_raw(name, text));
    tui.handle(Event::Input { text: raw });
    assert_eq!(tui.input.value(), "#new\nnow    ");
    assert_eq!(tui.input.cursor(), 12);
    // The core has it already, and the TUI can send it on.
    tui.sync_draft();
    assert_eq!(draft(&mut rx), None);
    assert_eq!(comp_expand(&tui.prompt_text()), "Brand new\nnow");
}

#[test]
fn an_ask_keeps_its_answers_out_of_the_draft() {
    let (mut tui, mut rx) = tui();
    tui.insert("mine");
    tui.sync_draft();
    assert_eq!(draft(&mut rx).as_deref(), Some("mine"));
    tui.form_start(None);
    let Some(Modal::Ask(ask)) = tui.modal.as_mut() else {
        panic!("no question is open");
    };
    ask.editor.insert("secret");
    tui.sync_draft();
    assert_eq!(draft(&mut rx), None);
    tui.handle(Event::Input { text: "set".into() });
    assert_eq!(tui.input.value(), "set");
    let Some(Modal::Ask(ask)) = tui.modal.as_ref() else {
        panic!("the question closed");
    };
    assert_eq!(ask.editor.value(), "secret");
}
