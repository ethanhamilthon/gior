use super::*;
use crate::config::theme::Input;
use crate::prefix::Lead;
use crate::theme::paint;
use crate::widget::View;
use crossterm::event::KeyModifiers;

fn press(e: &mut Editor, code: KeyCode, mods: KeyModifiers, cols: usize) -> Key {
    let k = KeyEvent::new(code, mods);
    e.key(&k, &TermEvent::Key(k), cols, false)
}

fn view(lead: &str, title: Option<&str>, masked: bool, max_rows: Option<usize>) -> View<'static> {
    View {
        width: 20,
        room: 5,
        lead: Lead {
            text: lead.into(),
            width: lead.len(),
        },
        title: title.map(Into::into),
        title_style: Input::DEFAULT.title,
        masked,
        max_rows,
        paint: &|s| s.to_string(),
    }
}

#[test]
fn keys_edit_and_the_owner_gets_the_rest() {
    let mut e = Editor::default();
    let none = KeyModifiers::NONE;
    assert_eq!(press(&mut e, KeyCode::Char('a'), none, 10), Key::Edited);
    assert_eq!(
        press(&mut e, KeyCode::Enter, KeyModifiers::SHIFT, 10),
        Key::Edited
    );
    assert_eq!(press(&mut e, KeyCode::Char('b'), none, 10), Key::Edited);
    assert_eq!(e.value(), "a\nb");
    assert_eq!(press(&mut e, KeyCode::Enter, none, 10), Key::Submit);
    assert_eq!(press(&mut e, KeyCode::Esc, none, 10), Key::Esc);
    assert_eq!(
        press(&mut e, KeyCode::Char('c'), KeyModifiers::CONTROL, 10),
        Key::Quit
    );
    assert_eq!(e.value(), "a\nb");
}

#[test]
fn up_and_down_move_between_wrapped_rows() {
    let mut e = Editor::default();
    e.set("abcdef".into());
    assert_eq!(e.cursor(), 6);
    press(&mut e, KeyCode::Up, KeyModifiers::NONE, 3);
    assert_eq!(e.cursor(), 3);
    press(&mut e, KeyCode::Home, KeyModifiers::NONE, 3);
    assert_eq!(e.cursor(), 3);
    press(&mut e, KeyCode::Up, KeyModifiers::NONE, 3);
    assert_eq!(e.cursor(), 0);
}

#[test]
fn lines_show_the_title_the_lead_and_a_mask() {
    let mut e = Editor::default();
    e.set("secret".into());
    let (lines, cursor) = e.lines(&view("> ", Some("API key"), true, None));
    assert_eq!(
        lines,
        [
            paint(&Input::DEFAULT.title, "API key"),
            "> ••••••".to_string()
        ]
    );
    assert_eq!(cursor, (1, 8));
}

#[test]
fn a_long_title_wraps_and_leaves_a_row_for_the_text() {
    let mut e = Editor::default();
    let title = "Base URL for clip (now http://x; empty keeps it)";
    let (lines, cursor) = e.lines(&view("> ", Some(title), false, None));
    let rows = ["Base URL for clip", "(now http://x; empty", "keeps it)"];
    let want: Vec<String> = rows
        .iter()
        .map(|r| paint(&Input::DEFAULT.title, r))
        .collect();
    assert_eq!(lines[..3], want[..]);
    assert_eq!((lines.len(), cursor), (4, (3, 2)));
    let short = View {
        room: 2,
        ..view("> ", Some(title), false, None)
    };
    assert_eq!(e.lines(&short).0.len(), 2);
}

#[test]
fn lines_scroll_to_keep_the_cursor_in_view() {
    let mut e = Editor::default();
    e.set("a\nb\nc\nd".into());
    let (lines, cursor) = e.lines(&view("> ", None, false, Some(2)));
    assert_eq!(lines, ["> c", "  d"]);
    assert_eq!(cursor, (1, 3));
}
