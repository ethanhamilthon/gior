//! Questions for the user (`t.pick`, `t.ask`): an event goes to the client and the Lua
//! code blocks until the matching pick or ask brings the reply. The wait does not count
//! against the tool call's deadline; the user's `Esc` or a client that left ends it.

use crate::events;
use crate::tools::RunCtx;
use crate::types::Event;
use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::{Sender, channel};
use std::sync::{LazyLock, Mutex, MutexGuard};
use std::time::{Duration, Instant};

type Pending = HashMap<u64, (bool, Sender<Option<String>>)>;

static PENDING: LazyLock<Mutex<Pending>> = LazyLock::new(Mutex::default);
static INPUT_CLOSED: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);
static NEXT: AtomicU64 = AtomicU64::new(1);

pub fn input_closed() {
    INPUT_CLOSED.store(true, Ordering::Release);
}
pub fn input_open() {
    INPUT_CLOSED.store(false, Ordering::Release);
}

fn pending() -> MutexGuard<'static, Pending> {
    PENDING.lock().unwrap_or_else(|e| e.into_inner())
}

/// The reply to question `id` (`None`: dismissed). Unknown ids are ignored.
pub fn answer(id: u64, pick: bool, value: Option<String>) {
    let mut pending = pending();
    if pending.get(&id).is_some_and(|(p, _)| *p == pick)
        && let Some((_, tx)) = pending.remove(&id)
    {
        tx.send(value).ok();
    }
}

/// Push the tool call's deadline back by the time spent waiting.
fn pause(ctx: &RunCtx, since: Instant) {
    if let Some((_, deadline)) = ctx.lock().unwrap().as_mut() {
        *deadline += since.elapsed();
    }
}

/// Ask the client the question `event(id)` and wait for the reply. `ctx` is the running
/// tool call (its cancellation ends the wait). `Ok(None)` means it was dismissed.
pub fn ask(ctx: &RunCtx, event: impl FnOnce(u64) -> Event) -> Result<Option<String>, String> {
    if crate::config::client::loading() {
        return Err(
            "dialogs are unavailable during configuration; ask in a command or hook".into(),
        );
    }
    if INPUT_CLOSED.load(Ordering::Acquire) {
        return Ok(None);
    }
    let id = NEXT.fetch_add(1, Ordering::Relaxed);
    let (tx, rx) = channel();
    let event = event(id);
    pending().insert(id, (matches!(event, Event::Pick { .. }), tx));
    let cancel = ctx.lock().unwrap().as_ref().map(|(c, _)| c.clone());
    let started = Instant::now();
    let mut reason = (!events::send(event)).then_some("no UI is connected");
    while reason.is_none() {
        if let Ok(value) = rx.recv_timeout(Duration::from_millis(50)) {
            pause(ctx, started);
            return Ok(value);
        }
        if INPUT_CLOSED.load(Ordering::Acquire) {
            pending().remove(&id);
            events::send(Event::Close { id });
            pause(ctx, started);
            return Ok(None);
        }
        reason = match () {
            _ if cancel.as_ref().is_some_and(|c| c.is_cancelled()) => Some("interrupted by user"),
            _ if !events::connected() => Some("the UI went away"),
            _ => None,
        };
    }
    pending().remove(&id); // nobody waits for it any more
    events::send(Event::Close { id });
    pause(ctx, started);
    Err(reason.unwrap_or_default().into())
}

#[cfg(test)]
#[path = "dialog_tests.rs"]
mod tests;
