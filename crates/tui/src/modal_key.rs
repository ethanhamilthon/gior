//! Keys while a picker or an ask is open, and closing, replacing and dismissing them:
//! a question from `t.pick` or `t.ask` that goes away unanswered is answered with nothing.

use crate::Tui;
use crate::modal::Modal;
use crate::widget::{EditorKey, PickerKey};
use crossterm::event::{Event as TermEvent, KeyCode, KeyEvent, KeyModifiers};
use tuse_core::types::Request;

impl Tui {
    #[cfg(test)]
    pub(crate) fn asking(&self) -> bool {
        matches!(self.modal, Some(Modal::Ask(_)))
    }

    /// Show `modal`; a question it replaces is dismissed.
    pub(crate) fn open(&mut self, modal: Modal) {
        let old = self.modal.replace(modal);
        self.dismiss(old);
    }

    /// Close the open modal, dismissing it if it is a question.
    pub(crate) fn close_modal(&mut self) {
        let old = self.modal.take();
        self.dismiss(old);
    }

    /// A question that is gone without an answer: tell the core, so its Lua code goes on.
    fn dismiss(&self, modal: Option<Modal>) {
        if let Some(id) = modal.as_ref().and_then(Modal::reply_id) {
            self.tx
                .send(if matches!(modal, Some(Modal::Ask(_))) {
                    Request::Ask { id, value: None }
                } else {
                    Request::Pick { id, value: None }
                })
                .ok();
        }
    }

    /// Close the picker; a `/` or `#` one gives its query and `rest` back to the prompt.
    fn close_picker(&mut self, rest: &str) {
        if let Some(Modal::Pick(o)) = &self.modal
            && o.trigger.is_some()
        {
            self.input.insert(&format!("{}{rest}", o.picker.query()));
        }
        self.close_modal();
    }

    /// Backspace on an empty query: close the picker and the `/` or `#` that opened it.
    fn close_back(&mut self) {
        if matches!(&self.modal, Some(Modal::Pick(o)) if o.trigger.is_some()) {
            self.input.backspace();
        }
        self.close_modal();
    }

    /// A key while a picker or an ask is open. Ctrl+C always quits.
    pub(crate) fn modal_key(&mut self, k: &KeyEvent, ev: &TermEvent) -> bool {
        let ctrl = k.modifiers.contains(KeyModifiers::CONTROL);
        if ctrl && k.code == KeyCode::Char('c') {
            return false;
        }
        match self.modal.as_mut() {
            Some(Modal::Pick(o)) => match (k.code, o.trigger) {
                // A word ends a `/` or `#` query: it goes back to the prompt.
                (KeyCode::Char(c), Some(_)) if c.is_whitespace() && !ctrl => {
                    self.close_picker(&c.to_string())
                }
                _ => match o.picker.key(k, ev) {
                    PickerKey::Pick(i) => return self.choose(i),
                    PickerKey::Esc => self.close_picker(""),
                    PickerKey::Back => self.close_back(),
                    PickerKey::Edited if o.trigger == Some('@') => o.refresh_files(),
                    // Typing that matches nothing (a path, an email) is just text.
                    PickerKey::Edited if o.trigger.is_some() && o.picker.unmatched() => {
                        self.close_picker("")
                    }
                    PickerKey::Edited => {}
                },
            },
            Some(Modal::Ask(a)) => {
                let lead = a.lead(self.width, self.frame);
                let cols = self.width.saturating_sub(lead.width + 1);
                match a.editor.key(k, ev, cols, a.masked) {
                    EditorKey::Submit => self.ask_submit(),
                    EditorKey::Esc => self.close_modal(),
                    EditorKey::Quit => return false,
                    EditorKey::Edited => {}
                }
            }
            None => {}
        }
        true
    }
}

#[cfg(test)]
#[path = "question_tests.rs"]
mod tests;
