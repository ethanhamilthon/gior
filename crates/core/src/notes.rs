//! `t.info`, `t.error` and `t.render`: notes for the user in the current session. They go
//! to the client at once and wait in a queue for the run, which keeps them in the session
//! (`Message::Note`), so a resumed session shows them again.

use crate::events;
use crate::run::Run;
use crate::types::{Message, Note};
use std::sync::Mutex;
use tokio::sync::mpsc::UnboundedSender;

static QUEUE: Mutex<Vec<Note>> = Mutex::new(Vec::new());
static WAKE: Mutex<Option<UnboundedSender<()>>> = Mutex::new(None);

/// The client is connected: show the notes from before (the user config); `wake` asks the
/// core to save an idle run.
pub fn attach(wake: UnboundedSender<()>) {
    for note in QUEUE.lock().unwrap().iter() {
        events::send(note.event());
    }
    *WAKE.lock().unwrap() = Some(wake);
}

pub fn add(note: Note) -> mlua::Result<()> {
    events::send(note.event());
    QUEUE.lock().unwrap().push(note);
    if let Some(wake) = WAKE.lock().unwrap().as_ref() {
        wake.send(()).ok();
    }
    Ok(())
}

impl Run {
    /// Move the queued notes into the session; a pinned render replaces the one with its pin.
    pub fn take_notes(&mut self) {
        let notes = std::mem::take(&mut *QUEUE.lock().unwrap());
        for note in notes {
            if let Note::Render {
                pin: Some(pin),
                text,
                ..
            } = &note
            {
                let same = |m: &Message| matches!(m, Message::Note(Note::Render { pin: Some(p), .. }) if p == pin);
                self.session.messages.retain(|m| !same(m));
                if text.is_empty() {
                    continue;
                }
            }
            self.session.messages.push(Message::Note(note));
        }
    }
}

#[cfg(test)]
#[path = "notes_tests.rs"]
mod tests;
