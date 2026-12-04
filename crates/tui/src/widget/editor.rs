//! The multiline editor widget on top of `tui_input`: text, cursor, row movement and
//! scrolling. It knows nothing of the app: the owner passes the width and decides what
//! `Key::Submit`, `Key::Esc` and `Key::Quit` mean, and draws it with a `View`.

use super::layout::{Row, layout, row_end};
use crossterm::event::{Event as TermEvent, KeyCode, KeyEvent, KeyModifiers};
use tui_input::backend::crossterm::EventHandler;
use tui_input::{Input, InputRequest};

/// What a key did that the editor leaves to its owner.
#[derive(Debug, PartialEq)]
pub(crate) enum Key {
    Edited,
    Submit,
    Esc,
    Quit,
}

#[derive(Default)]
pub(crate) struct Editor {
    input: Input,
    pub(super) scroll: usize,
}

/// Normalize line endings and tabs of text that enters the editor.
pub(crate) fn clean(s: &str) -> String {
    let s = s.replace("\r\n", "\n").replace('\r', "\n");
    s.replace('\t', "    ")
}

impl Editor {
    pub fn value(&self) -> &str {
        self.input.value()
    }

    pub fn cursor(&self) -> usize {
        self.input.cursor()
    }

    pub fn reset(&mut self) {
        self.input.reset();
    }

    /// Replace the text; the cursor goes to its end.
    pub fn set(&mut self, text: String) {
        self.input = Input::new(text);
    }

    /// Insert text at the cursor.
    pub fn insert(&mut self, text: &str) {
        let text = clean(text);
        let cur = self.cursor();
        let value = self.value();
        let at = value
            .char_indices()
            .nth(cur)
            .map_or(value.len(), |(i, _)| i);
        let value = format!("{}{text}{}", &value[..at], &value[at..]);
        self.input = Input::new(value).with_cursor(cur + text.chars().count());
    }

    /// Apply a terminal event (typing, cursor keys); whether the text changed.
    pub fn edit(&mut self, ev: &TermEvent) -> bool {
        self.input.handle_event(ev).is_some_and(|s| s.value)
    }

    /// Delete the char before the cursor.
    pub fn backspace(&mut self) {
        self.input.handle(InputRequest::DeletePrevChar);
    }

    /// Rows and cursor (row, column) for `cols` text columns; `masked` shows bullets.
    pub(super) fn rows(&self, cols: usize, masked: bool) -> (Vec<Row>, (usize, usize)) {
        let value = match masked {
            true => "•".repeat(self.value().chars().count()),
            false => self.value().into(),
        };
        layout(&value, self.cursor(), cols)
    }

    fn set_cursor(&mut self, cursor: usize) {
        self.input = Input::new(self.value().to_string()).with_cursor(cursor);
    }

    /// Move the cursor one visual row up or down, keeping the column.
    fn move_row(&mut self, up: bool, cols: usize, masked: bool) {
        let (rows, (r, c)) = self.rows(cols, masked);
        let r = match up {
            true if r > 0 => r - 1,
            false if r + 1 < rows.len() => r + 1,
            _ => return,
        };
        self.set_cursor(rows[r].start + c.min(row_end(&rows, r)));
    }

    /// Jump to the start or the end of the current visual row.
    fn row_edge(&mut self, end: bool, cols: usize, masked: bool) {
        let (rows, (r, _)) = self.rows(cols, masked);
        let col = if end { row_end(&rows, r) } else { 0 };
        self.set_cursor(rows[r].start + col);
    }

    /// Edit with a key: multiline (Shift/Alt+Enter, Ctrl+J), row movement, line edges.
    /// `cols` is the text width the editor is drawn with.
    pub fn key(&mut self, k: &KeyEvent, ev: &TermEvent, cols: usize, masked: bool) -> Key {
        let mods = k.modifiers;
        let ctrl = |c| k.code == KeyCode::Char(c) && mods == KeyModifiers::CONTROL;
        match k.code {
            KeyCode::Enter if mods.intersects(KeyModifiers::SHIFT | KeyModifiers::ALT) => {
                self.insert("\n")
            }
            _ if ctrl('j') => self.insert("\n"),
            KeyCode::Home => self.row_edge(false, cols, masked),
            KeyCode::End => self.row_edge(true, cols, masked),
            _ if ctrl('a') => self.row_edge(false, cols, masked),
            _ if ctrl('e') => self.row_edge(true, cols, masked),
            KeyCode::Char('c') if mods.contains(KeyModifiers::CONTROL) => return Key::Quit,
            KeyCode::Esc => return Key::Esc,
            KeyCode::Up => self.move_row(true, cols, masked),
            KeyCode::Down => self.move_row(false, cols, masked),
            KeyCode::Enter => return Key::Submit,
            _ => _ = self.edit(ev),
        }
        Key::Edited
    }
}

#[cfg(test)]
#[path = "editor_tests.rs"]
mod tests;
