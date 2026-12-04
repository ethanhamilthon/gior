use super::*;
use crate::config::theme::{BOLD, Picker as PickerStyles, Style};
use crate::theme::paint;
use crossterm::event::{Event, KeyCode, KeyEvent, KeyModifiers};

fn key(code: KeyCode) -> Event {
    Event::Key(KeyEvent::new(code, KeyModifiers::NONE))
}

#[test]
fn commands_show_the_input_on_its_own_line() {
    let cmd = |name: &str, desc: &str| Command {
        name: name.into(),
        desc: desc.into(),
        ..Default::default()
    };
    let mut open = Open::commands(&[
        cmd("new", "Start a new session"),
        cmd("provider", "Add a provider"),
    ]);
    let (lines, cursor) = open.picker.lines(80, 24, 0);
    assert_eq!(
        lines,
        [
            paint(&PickerStyles::DEFAULT.title, "Commands:"),
            "/ ".into(),
            format!(
                "> {}       {}",
                paint(&Style::attrs(BOLD), "/new"),
                paint(&PickerStyles::DEFAULT.description, "Start a new session")
            ),
            format!(
                "  /provider  {}",
                paint(&PickerStyles::DEFAULT.description, "Add a provider")
            ),
        ]
    );
    assert_eq!(cursor, (1, 2));
    for c in ['r', 'o'] {
        open.picker.edit(&key(KeyCode::Char(c)));
    }
    open.picker.edit(&key(KeyCode::Home));
    open.picker.edit(&key(KeyCode::Char('p')));
    let (lines, cursor) = open.picker.lines(80, 24, 0);
    assert_eq!(lines[1], "/ pro");
    assert_eq!(cursor, (1, 3));
    let chosen = open.picker.chosen().unwrap();
    assert!(matches!(&open.picks[chosen], Pick::Command(name) if name == "provider"));
    assert_eq!((open.trigger, Open::models(&[]).trigger), (Some('/'), None));
}

#[test]
fn each_picker_has_its_own_input_prefix() {
    for (open, prefix) in [
        (Open::completes(&[]), "# "),
        (Open::sessions(&[]), "↶ "),
        (Open::models(&[]), "◇ "),
        (Open::efforts("provider", "model"), "≋ "),
    ] {
        let (lines, cursor) = open.picker.lines(80, 24, 0);
        assert_eq!(lines[1], prefix);
        assert_eq!(cursor, (1, textwrap::core::display_width(prefix)));
    }
}

#[test]
fn long_input_scrolls_and_the_list_stays_within_the_frame() {
    let mut picker = Open::models(&[]).picker;
    picker.edit(&Event::Paste("abcdefgh".into()));
    let (lines, cursor) = picker.lines(7, 3, 0);
    assert_eq!(lines[1], "◇ efgh");
    assert_eq!(cursor, (1, 6));
    picker.edit(&key(KeyCode::Home));
    assert_eq!(picker.lines(7, 3, 0).0[1], "◇ abcde");

    let mut picker = Open::efforts("provider", "model").picker;
    picker.select(true);
    let (lines, cursor) = picker.lines(7, 3, 0);
    assert_eq!(lines.len(), 3);
    assert!(lines[2].starts_with("> ") && lines[2].contains("max"));
    assert_eq!(cursor, (1, 2));
}
