use crate::Tui;
use crate::modal::Modal;
use crate::pickers::Pick;
use crossterm::event::{Event as TermEvent, KeyCode, KeyEvent, KeyModifiers};
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use tuse_core::types::{Command, Request};

fn tui() -> (Tui, UnboundedReceiver<Request>) {
    let (tx, rx) = unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    tui.apply(
        "commands",
        "list",
        serde_json::json!(vec![Command {
            name: "new".into(),
            desc: "Start a new session".into(),
            ..Default::default()
        }]),
    )
    .unwrap();
    (tui, rx)
}

fn press(tui: &mut Tui, code: KeyCode, mods: KeyModifiers) {
    assert!(tui.key(TermEvent::Key(KeyEvent::new(code, mods))));
}

fn typed(tui: &mut Tui, text: &str) {
    for c in text.chars() {
        press(tui, KeyCode::Char(c), KeyModifiers::NONE);
    }
}

#[test]
fn slash_at_a_word_start_opens_the_command_picker() {
    let (mut tui, mut rx) = tui();
    typed(&mut tui, "draft /");
    let Some(Modal::Pick(open)) = &tui.modal else {
        panic!("no picker");
    };
    assert_eq!(open.trigger, Some('/'));
    assert!(matches!(&open.picks[0], Pick::Command(name) if name == "new"));
    press(&mut tui, KeyCode::Enter, KeyModifiers::NONE);
    assert!(matches!(rx.try_recv(), Ok(Request::Command { name, .. }) if name == "new"));
    assert!(tui.modal.is_none());
    assert_eq!(tui.input.value(), "draft ");
}

#[test]
fn slash_inside_a_word_is_text() {
    let (mut tui, _rx) = tui();
    typed(&mut tui, "src/main.rs");
    assert!(tui.modal.is_none());
    assert_eq!(tui.input.value(), "src/main.rs");
}

#[test]
fn a_query_that_matches_nothing_goes_back_to_the_prompt() {
    let (mut tui, mut rx) = tui();
    typed(&mut tui, "/ne");
    assert!(tui.modal.is_some());
    typed(&mut tui, "tc/hosts");
    assert!(tui.modal.is_none());
    assert_eq!(tui.input.value(), "/netc/hosts");
    assert!(rx.try_recv().is_err());
}

#[test]
fn escape_keeps_what_was_typed() {
    let (mut tui, mut rx) = tui();
    typed(&mut tui, "draft /n");
    press(&mut tui, KeyCode::Esc, KeyModifiers::NONE);
    assert!(tui.modal.is_none());
    assert_eq!(tui.input.value(), "draft /n");
    assert!(rx.try_recv().is_err());
}

#[test]
fn a_file_chosen_from_at_is_inserted() {
    let (mut tui, _rx) = tui();
    tui.modal = Some(crate::modal::Open::files(vec!["a.txt".into(), "src/main.rs".into()]).into());
    tui.insert("see @");
    typed(&mut tui, "main");
    press(&mut tui, KeyCode::Enter, KeyModifiers::NONE);
    assert!(tui.modal.is_none());
    assert_eq!(tui.input.value(), "see @src/main.rs ");
}
#[test]
fn explicit_path_can_be_pasted_and_browsed() {
    let root = std::env::temp_dir().join(format!("tuse-picker-{}", std::process::id()));
    std::fs::create_dir_all(root.join("nested")).unwrap();
    std::fs::write(root.join("nested/.env"), "").unwrap();
    let (mut tui, _rx) = tui();
    tui.insert("@");
    tui.modal = Some(crate::modal::Open::files(vec![]).into());
    tui.key(TermEvent::Paste(format!("{}/nest", root.display())));
    press(&mut tui, KeyCode::Enter, KeyModifiers::NONE);
    press(&mut tui, KeyCode::Enter, KeyModifiers::NONE);
    assert_eq!(
        tui.input.value(),
        format!("@{}/nested/.env ", root.display())
    );
    std::fs::remove_dir_all(root).unwrap();
}
