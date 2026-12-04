use crate::Tui;
use crate::modal::Modal;
use crossterm::event::{Event as TermEvent, KeyCode, KeyEvent, KeyModifiers};
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use tuse_core::types::{Event, PickItem, Request};

fn tui() -> (Tui, UnboundedReceiver<Request>) {
    let (tx, rx) = unbounded_channel();
    (Tui::new(tx, 80, 24), rx)
}

fn press(tui: &mut Tui, code: KeyCode) {
    let key = KeyEvent::new(code, KeyModifiers::NONE);
    assert!(tui.key(TermEvent::Key(key)));
}

fn pick(id: u64, prefix: &str) -> Event {
    let item = |key: &str, desc: &str| PickItem {
        key: key.into(),
        label: key.to_uppercase(),
        desc: desc.into(),
    };
    Event::Pick {
        id,
        title: "Which?".into(),
        prefix: prefix.into(),
        items: vec![item("a", "first"), item("b", "second")],
    }
}

fn ask(id: u64) -> Event {
    Event::Ask {
        id,
        title: "Name?".into(),
        prefix: "ask".into(),
    }
}

fn answer(rx: &mut UnboundedReceiver<Request>) -> Option<(u64, Option<String>)> {
    match rx.try_recv() {
        Ok(Request::Ask { id, value } | Request::Pick { id, value }) => Some((id, value)),
        _ => None,
    }
}

#[test]
fn a_pick_answers_with_the_key_of_the_chosen_item() {
    let (mut tui, mut rx) = tui();
    tui.handle(pick(7, "model"));
    let lines = tui.modal.as_mut().unwrap().lines(80, 24, 0).0;
    assert_eq!(lines[1], "◇ ");
    press(&mut tui, KeyCode::Down);
    press(&mut tui, KeyCode::Enter);
    assert_eq!(answer(&mut rx), Some((7, Some("b".into()))));
    assert!(tui.modal.is_none());
}

#[test]
fn escape_dismisses_a_question() {
    for event in [pick(3, "pick"), ask(3)] {
        let (mut tui, mut rx) = tui();
        tui.handle(event);
        press(&mut tui, KeyCode::Esc);
        assert_eq!(answer(&mut rx), Some((3, None)));
        assert!(tui.modal.is_none());
    }
}

#[test]
fn an_ask_answers_with_the_typed_text() {
    let (mut tui, mut rx) = tui();
    tui.insert("my draft");
    tui.handle(ask(4));
    assert!(tui.asking());
    for c in "Ada".chars() {
        press(&mut tui, KeyCode::Char(c));
    }
    press(&mut tui, KeyCode::Enter);
    assert_eq!(answer(&mut rx), Some((4, Some("Ada".into()))));
    assert_eq!((tui.modal.is_none(), tui.input.value()), (true, "my draft"));
    tui.handle(ask(5));
    press(&mut tui, KeyCode::Enter);
    assert_eq!(answer(&mut rx), Some((5, Some(String::new()))));
}

#[test]
fn a_new_question_dismisses_the_one_it_replaces() {
    let (mut tui, mut rx) = tui();
    tui.handle(ask(1));
    tui.handle(pick(2, "pick"));
    assert_eq!(answer(&mut rx), Some((1, None)));
    assert!(matches!(&tui.modal, Some(Modal::Pick(o)) if o.reply == Some(2)));
}

#[test]
fn close_removes_a_question_without_answering() {
    let (mut tui, mut rx) = tui();
    tui.handle(ask(8));
    tui.handle(Event::Close { id: 9 });
    assert!(tui.asking());
    tui.handle(Event::Close { id: 8 });
    assert!(tui.modal.is_none() && answer(&mut rx).is_none());
}
