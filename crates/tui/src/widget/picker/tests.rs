use super::*;
use crossterm::event::{Event, KeyEvent, KeyModifiers};

fn press(code: KeyCode) -> (KeyEvent, Event) {
    let k = KeyEvent::new(code, KeyModifiers::NONE);
    (k, Event::Key(k))
}

fn type_in(picker: &mut Picker, text: &str) {
    for c in text.chars() {
        picker.edit(&press(KeyCode::Char(c)).1);
    }
}

fn food() -> Picker {
    let items = vec![
        Item::new("apple", "fruit"),
        Item::new("beet", "vegetable\nsecond line"),
        Item::new("cherry", "fruit"),
    ];
    Picker::new("Food", Kind::Model, items)
}

#[test]
fn picks_by_the_index_it_was_built_with() {
    let mut picker = food();
    type_in(&mut picker, "fruit");
    picker.select(false);
    assert_eq!(picker.chosen(), Some(2));
    let (k, ev) = press(KeyCode::Enter);
    assert_eq!(picker.key(&k, &ev), Key::Pick(2));
}

#[test]
fn label_matches_come_before_description_matches() {
    let mut picker = food();
    type_in(&mut picker, "e");
    assert_eq!(picker.chosen(), Some(0));
    let items = vec![
        Item::new("/context", "model settings"),
        Item::new("/models", ""),
    ];
    let mut picker = Picker::new("Commands", Kind::Command, items);
    type_in(&mut picker, "mo");
    assert_eq!(picker.chosen(), Some(1));
}

#[test]
fn only_the_first_line_of_a_description_is_searched() {
    let mut picker = food();
    type_in(&mut picker, "second");
    let (k, ev) = press(KeyCode::Enter);
    assert_eq!((picker.chosen(), picker.key(&k, &ev)), (None, Key::Edited));
    assert!(picker.lines(80, 24, 0).0.contains(&crate::theme::paint(
        &crate::config::theme::Picker::DEFAULT.description,
        "  No matches"
    )));
}

#[test]
fn esc_and_an_empty_backspace_are_left_to_the_owner() {
    let mut picker = food();
    let (k, ev) = press(KeyCode::Esc);
    assert_eq!(picker.key(&k, &ev), Key::Esc);
    type_in(&mut picker, "a");
    let (k, ev) = press(KeyCode::Backspace);
    assert_eq!(picker.key(&k, &ev), Key::Edited);
    assert_eq!(picker.query(), "");
    assert_eq!(picker.key(&k, &ev), Key::Back);
}

#[test]
fn picker_height_includes_spacing_and_keeps_selection_visible() {
    let (settings, errors) = crate::config::parse(&serde_json::json!({
        "lines": {"picker": 5},
        "bg": {"picker": "#123456"},
        "spaces": {"picker": {"top": 1, "margin_bottom": 1}},
    }));
    assert!(errors.is_empty());
    let mut picker = food();
    picker.select(true);
    let (rows, (row, col)) = picker.lines_with(40, 24, 0, &settings);
    assert_eq!((rows.len(), row, col), (5, 2, 2));
    assert!(rows[2].contains("◇ "));
    assert!(rows[3].contains("cherry"));
    assert_eq!(rows[4], "\x1b[49m");
}

#[test]
fn picker_colors_are_independent() {
    let (settings, errors) = crate::config::parse(&serde_json::json!({
        "ui": {"picker": {"title": "#010000", "text": "#020000", "element": "#030000",
            "arrow": "#040000", "description": "#050000"}},
    }));
    assert!(errors.is_empty(), "{errors:?}");
    let mut picker = food();
    type_in(&mut picker, "fruit");
    let (rows, cursor) = picker.lines_with(40, 24, 0, &settings);
    assert_eq!(cursor, (1, 7));
    assert!(rows[0].contains("38;2;1;0;0mFood:"));
    assert!(rows[1].contains("38;2;2;0;0mfruit"));
    assert!(rows[2].contains("38;2;4;0;0m>"));
    assert!(rows[2].contains("1;38;2;3;0;0mapple"));
    assert!(rows[2].contains("38;2;5;0;0mfruit"));
    assert!(rows[3].contains("\x1b[38;2;3;0;0mcherry"));
}

#[test]
fn a_long_title_wraps_and_keeps_the_input_and_an_item() {
    let picker = Picker::new(
        "Pick the provider to update now",
        Kind::Model,
        vec![Item::new("a", "")],
    );
    let (rows, (row, _)) = picker.lines(16, 24, 0);
    assert!(rows[0].contains("Pick the") && rows[2].contains("update now:"));
    assert_eq!(row, 3);
    let (rows, (row, _)) = picker.lines(16, 3, 0);
    assert_eq!((rows.len(), row), (3, 1));
}
