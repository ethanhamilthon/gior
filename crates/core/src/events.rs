//! The channel to the client for Lua code that talks to the UI (`t.input`, `t.pick`,
//! `t.ask`): `serve` attaches it once the client is connected.

use crate::types::Event;
use std::sync::{Mutex, MutexGuard};
use tokio::sync::mpsc::UnboundedSender;

static TX: Mutex<Option<UnboundedSender<Event>>> = Mutex::new(None);

/// Serializes tests that attach their own channel.
#[cfg(test)]
pub static TEST_LOCK: Mutex<()> = Mutex::new(());

fn tx() -> MutexGuard<'static, Option<UnboundedSender<Event>>> {
    TX.lock().unwrap_or_else(|e| e.into_inner())
}

pub fn attach(sender: UnboundedSender<Event>) {
    crate::dialog::input_open();
    *tx() = Some(sender);
}

/// Send `event`; false if no client is attached or it is gone.
pub fn send(event: Event) -> bool {
    tx().as_ref().is_some_and(|tx| tx.send(event).is_ok())
}

/// Whether a client is attached and still listening.
pub fn connected() -> bool {
    tx().as_ref().is_some_and(|tx| !tx.is_closed())
}
