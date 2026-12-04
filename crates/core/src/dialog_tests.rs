use super::*;
use std::thread::{JoinHandle, sleep, spawn};
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use tokio_util::sync::CancellationToken;

type Answer = Result<Option<String>, String>;

/// Attach a fresh client channel; the guard keeps other tests off the global one.
fn client() -> (MutexGuard<'static, ()>, UnboundedReceiver<Event>) {
    let guard = events::TEST_LOCK.lock().unwrap_or_else(|e| e.into_inner());
    let (tx, rx) = unbounded_channel();
    events::attach(tx);
    (guard, rx)
}

fn ask_on(ctx: RunCtx) -> JoinHandle<Answer> {
    spawn(move || {
        ask(&ctx, |id| Event::Ask {
            id,
            title: "Q".into(),
            prefix: "ask".into(),
        })
    })
}

fn question(rx: &mut UnboundedReceiver<Event>) -> u64 {
    match rx.blocking_recv() {
        Some(Event::Ask { id, .. }) => id,
        other => panic!("expected a question, got {other:?}"),
    }
}

#[test]
fn the_reply_comes_back_and_dismissing_gives_none() {
    let (_g, mut rx) = client();
    for reply in [Some("hi".to_string()), None] {
        let waiting = ask_on(RunCtx::default());
        answer(question(&mut rx), false, reply.clone());
        assert_eq!(waiting.join().unwrap(), Ok(reply));
    }
    answer(u64::MAX, false, Some("nobody asked".into()));
}

#[test]
fn the_users_cancel_ends_the_wait_and_closes_the_question() {
    let (_g, mut rx) = client();
    let token = CancellationToken::new();
    let ctx = RunCtx::default();
    *ctx.lock().unwrap() = Some((token.clone(), Instant::now() + Duration::from_secs(60)));
    let waiting = ask_on(ctx);
    let id = question(&mut rx);
    token.cancel();
    assert_eq!(waiting.join().unwrap(), Err("interrupted by user".into()));
    assert!(matches!(rx.blocking_recv(), Some(Event::Close { id: closed }) if closed == id));
}

#[test]
fn waiting_does_not_use_up_the_deadline() {
    let (_g, mut rx) = client();
    let ctx = RunCtx::default();
    let deadline = Instant::now() + Duration::from_secs(60);
    *ctx.lock().unwrap() = Some((CancellationToken::new(), deadline));
    let waiting = ask_on(ctx.clone());
    let id = question(&mut rx);
    sleep(Duration::from_millis(300));
    answer(id, false, None);
    waiting.join().unwrap().unwrap();
    let pushed = ctx.lock().unwrap().as_ref().unwrap().1;
    assert!(pushed >= deadline + Duration::from_millis(250));
}

#[test]
fn no_client_or_a_client_that_left_is_an_error() {
    let (_g, mut rx) = client();
    let waiting = ask_on(RunCtx::default());
    question(&mut rx);
    drop(rx);
    assert_eq!(waiting.join().unwrap(), Err("the UI went away".into()));
    let again = ask_on(RunCtx::default());
    assert_eq!(again.join().unwrap(), Err("no UI is connected".into()));
}
