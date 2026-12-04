//! The main loop: core events, terminal events and animation ticks, until the user quits.

use crate::Tui;
use crossterm::event::EventStream;
use futures::StreamExt;
use std::io::{Write, stdout};
use std::time::Duration;
use tokio::sync::mpsc::UnboundedReceiver;
use tuse_core::types::Event;

impl Tui {
    pub(crate) async fn run(&mut self, rx: &mut UnboundedReceiver<Event>) -> anyhow::Result<()> {
        let mut term = EventStream::new();
        let mut tick = tokio::time::interval(Duration::from_millis(100));
        tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);
        while !self.quit {
            self.sync_draft();
            self.draw()?;
            tokio::select! {
                ev = rx.recv() => match ev {
                    Some(ev) => {
                        self.handle(ev);
                        // Apply everything already queued before redrawing, so a
                        // fast stream costs one frame per batch, not per token.
                        while let Ok(ev) = rx.try_recv() {
                            self.handle(ev);
                        }
                    }
                    None => break,
                },
                Some(ev) = term.next() => if !self.key(ev?) { break },
                _ = tick.tick(), if self.animating() => self.frame = self.frame.wrapping_add(1),
            }
        }
        let mut out = stdout();
        self.clear_area(&mut out)?;
        out.flush()?;
        Ok(())
    }
}
