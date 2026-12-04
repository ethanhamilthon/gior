//! Keyboard handling: prompt editing (keys of the editor widget), opening pickers
//! (`/` and `@` at the start of a word, `#` anywhere), cancel and quit. Keys of an
//! open picker or ask are in `modal`.

use crate::Tui;
use crate::comp;
use crate::modal::{Ask, Modal, Open, Then};
use crate::prefix::Kind;
use crate::widget::EditorKey;
use crossterm::event::{Event as TermEvent, KeyCode, KeyEvent, KeyEventKind, KeyModifiers};
use tuse_core::types::Request;

impl Tui {
    /// Run command `name` picked in the `/` picker; one that takes an argument asks for it.
    /// Commands never take arguments from the prompt text.
    pub(crate) fn run_command(&mut self, name: String) {
        let builtin = match name.as_str() {
            "quit" => {
                self.quit = true;
                return;
            }
            "context" => return self.context(),
            "models" => Some("model"),
            "providers" => Some("provider"),
            "resume" => Some("resume"),
            _ => None,
        };
        if let Some(n) = builtin {
            return self.command(n, "list", Default::default());
        }
        let cmd = self.commands.iter().find(|c| c.name == name);
        match cmd.and_then(|c| c.arg.clone()) {
            Some(title) => {
                let ask = Ask::new(&title, Kind::Command, false, Then::Command(name));
                self.modal = Some(Modal::Ask(ask));
            }
            None => {
                let args = serde_json::Value::Null;
                self.command(&name, "run", args);
            }
        }
    }

    /// The prompt as the core gets it (`#name` tokens in raw form).
    pub(crate) fn prompt_text(&self) -> String {
        comp::to_raw(self.input.value().trim(), &self.completes)
    }

    /// Insert text at the prompt cursor.
    pub(crate) fn insert(&mut self, s: &str) {
        self.input.insert(s);
    }

    pub(crate) fn submit(&mut self) {
        let text = self.prompt_text();
        if !text.is_empty() {
            self.input.reset();
            self.busy = true;
            self.tx.send(Request::Prompt { text }).ok();
        }
    }
    pub(crate) fn key(&mut self, ev: TermEvent) -> bool {
        match &ev {
            TermEvent::Resize(w, h) => (self.width, self.height) = (*w as usize, *h as usize),
            TermEvent::Paste(s) => match self.modal.as_mut() {
                Some(Modal::Pick(o)) => {
                    o.picker.edit(&ev);
                    o.refresh_files();
                }
                Some(Modal::Ask(a)) => a.editor.insert(s),
                None if s.is_empty() => self.paste(),
                None => self.insert(s),
            },
            TermEvent::Key(k) if k.kind != KeyEventKind::Release => {
                return match self.modal {
                    Some(_) => self.modal_key(k, &ev),
                    None => self.editor_key(k, &ev),
                };
            }
            _ => {}
        }
        true
    }

    /// Ctrl+V: insert the path of the clipboard image (or copied file), else its text.
    fn paste(&mut self) {
        if let Some(path) = crate::clip::image_path() {
            self.insert(&format!("{path} "));
        } else if let Some(text) = crate::clip::text() {
            self.insert(&text);
        }
    }

    fn editor_key(&mut self, k: &KeyEvent, ev: &TermEvent) -> bool {
        let paste = KeyModifiers::CONTROL | KeyModifiers::SUPER;
        if k.code == KeyCode::Char('v') && paste.contains(k.modifiers) && !k.modifiers.is_empty() {
            self.paste();
            return true;
        }
        let trigger = match k.code {
            KeyCode::Char(c @ ('/' | '@')) if self.word_start() => Some(c),
            KeyCode::Char('#') => Some('#'),
            _ => None,
        };
        let cols = self.width.saturating_sub(self.prompt_lead().width + 1);
        match self.input.key(k, ev, cols, false) {
            EditorKey::Quit => return false,
            EditorKey::Submit => self.submit(),
            EditorKey::Esc if self.busy => _ = self.tx.send(Request::Cancel),
            EditorKey::Esc | EditorKey::Edited => {}
        }
        match trigger {
            Some('/') => self.modal = Some(Open::commands(&self.commands).into()),
            Some('@') => {
                let files = crate::files::list(std::path::Path::new("."), "");
                self.modal = Some(Open::files(files).into());
            }
            // The picker opens when the list arrives (`completes/list`).
            Some(_) => self.command("completes", "list", Default::default()),
            None => {}
        }
        true
    }

    /// Whether the cursor is at the start of the prompt or right after a space.
    fn word_start(&self) -> bool {
        let at = self.input.cursor();
        at == 0 || (self.input.value().chars().nth(at - 1)).is_some_and(char::is_whitespace)
    }
}

#[cfg(test)]
#[path = "input_tests.rs"]
mod tests;
