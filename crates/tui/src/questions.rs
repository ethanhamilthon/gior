//! Events that open a picker or an ask: the lists the user asked for (sessions, models,
//! providers, completes) and `t.pick` / `t.ask` questions, plus closing a question nobody waits for.

use crate::Tui;
use crate::modal::{Ask, Modal, Open, Then};
use crate::prefix::Kind;
use tuse_core::types::Event;

impl Tui {
    pub(crate) fn question(&mut self, ev: Event) {
        match ev {
            Event::Pick {
                id,
                title,
                prefix,
                items,
            } => {
                let kind = Kind::named(&prefix).unwrap_or(Kind::Pick);
                self.open(Open::dialog(id, &title, kind, &items).into());
            }
            Event::Ask { id, title, prefix } => {
                let kind = Kind::named(&prefix).unwrap_or(Kind::Ask);
                self.open(Modal::Ask(Ask::new(&title, kind, false, Then::Reply(id))));
            }
            Event::Close { id } if self.modal.as_ref().and_then(Modal::reply_id) == Some(id) => {
                self.modal = None
            }
            _ => {}
        }
    }
}
