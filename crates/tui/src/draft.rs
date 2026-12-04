//! The prompt draft shared with the core: the TUI reports every change
//! (`Request::Draft`) and applies `Event::Input` (`t.input` in the user config).
//! The core speaks raw completes (`\comp\name[===[text]===]`, like prompts); only the
//! TUI knows `#name`, so it converts at this border. An open ask has its own editor,
//! so the draft is always the prompt's.

use crate::modal::Modal;
use crate::widget::clean;
use crate::{Tui, comp};
use tuse_core::types::{Complete, Request, comp_split};

impl Tui {
    /// Tell the core when the draft changed (it is what `t.input` reads).
    pub(crate) fn sync_draft(&mut self) {
        if self.input.value() != self.reported {
            self.reported = self.input.value().to_string();
            let text = comp::to_raw(&self.reported, &self.completes);
            self.tx.send(Request::Draft { text }).ok();
        }
    }

    /// `t.input = raw`: replace the draft and put the cursor at its end. It drops an open `/` or `#` query.
    pub(crate) fn set_draft(&mut self, raw: &str) {
        // Its completes must be known to send them again (the core may not list them yet).
        for (name, text) in comp_split(raw) {
            let known = |n: &str| self.completes.iter().any(|c| c.name == n);
            if let Some(name) = name.filter(|n| !known(n)) {
                let (name, text) = (name.into(), text.into());
                self.completes.push(Complete { name, text });
            }
        }
        let text = clean(&comp::collapse(raw).0);
        // The core already has this draft: do not report it back.
        self.reported = text.clone();
        if text == self.input.value() {
            return;
        }
        if matches!(&self.modal, Some(Modal::Pick(o)) if o.trigger.is_some()) {
            self.modal = None;
        }
        self.input.set(text);
    }
}

#[cfg(test)]
#[path = "draft_tests.rs"]
mod tests;
