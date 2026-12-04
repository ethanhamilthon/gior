//! Tuse core: the agent engine. `serve` reads client `Request`s and emits `Event`s;
//! clients (TUI, headless) never touch agent logic directly. Clients use only what
//! they share with it: the protocol (`types`).

pub mod api;
mod bridge;
mod commands;
mod completes;
pub mod config;
mod context;
mod define;
mod dialog;
mod events;
mod hooks;
mod input;
mod lua;
mod notes;
mod reload;
mod replay;
mod requests;
mod run;
mod session;
mod settings;
mod state;
mod store;
#[cfg(test)]
mod store_tests;
mod tools;
pub mod types;

use crate::types::{Event, Request};
use anyhow::Result;
use config::Config;
pub use config::CoreOptions;
use requests::{Action, SessionAction};
use run::Run;
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender, unbounded_channel};
use tokio_util::sync::CancellationToken;

fn cwd() -> Result<String> {
    Ok(std::env::current_dir()?.display().to_string())
}

/// One agent engine per process, shared by the config VM and the client.
pub struct Core(Config);
impl Core {
    pub fn new(options: CoreOptions) -> Result<Self> {
        Ok(Self(config::init(options)?))
    }

    pub async fn serve(
        self,
        mut rx: UnboundedReceiver<Request>,
        tx: UnboundedSender<Event>,
    ) -> Result<()> {
        let (core, mut notice_rx, mut wake_rx) = state::Core::new(&self.0, tx)?;
        core.send(Event::Client {
            config: config::client::get(),
        });
        input::attach();
        let mut idle = Some(core.new_run(None, "startup")?);
        let mut current = idle.as_ref().map_or(0, |r| r.session_id);
        let mut cancel = CancellationToken::new();
        let (done_tx, mut done_rx) = unbounded_channel::<state::Done>();
        let finish = |done| core.finish(done);
        let (ready_tx, mut ready_rx) = commands::channel();
        let mut jobs = tokio::task::JoinSet::new();
        let mut eof = false;
        loop {
            if eof && idle.is_some() && jobs.is_empty() && ready_rx.is_empty() {
                break;
            }
            let req = tokio::select! {
                _ = core.tx.closed() => break,
                Some(result) = jobs.join_next() => { result?; continue; },
                Some(done) = done_rx.recv() => {
                    // What came after the turn's last look at the inbox starts a new turn.
                    let interrupted = done.0.cancel.is_cancelled() || done.1.is_err();
                    idle = finish(done);
                    if !interrupted && !core.inbox.lock().unwrap().is_empty() {
                        cancel = core.start(idle.take().unwrap(), done_tx.clone());
                    }
                    continue;
                }
                Some((session, text)) = notice_rx.recv() => match session == current || session == 0 {
                    true => Request::Prompt { text },
                    false => continue,
                },
                Some(()) = wake_rx.recv() => {
                    if let Some(Err(e)) = idle.as_mut().map(Run::save) {
                        core.error(e);
                    }
                    continue;
                }
                Some(req) = ready_rx.recv() => req,
                req = rx.recv(), if !eof => {
                    let Some(req) = req else {
                        eof = true;
                        dialog::input_closed();
                        continue;
                    };
                    match commands::start(&mut jobs, req, ready_tx.clone(), core.tx.clone()) {
                        Some(req) => req,
                        None => continue,
                    }
                }
            };
            let Some(req) = core.dispatch(req, current, &mut jobs) else {
                continue;
            };
            match req {
                Action::Prompt(text) => {
                    core.inbox.lock().unwrap().push(text);
                    if let Some(run) = idle.take() {
                        cancel = core.start(run, done_tx.clone());
                    }
                }
                Action::Cancel => cancel.cancel(),
                Action::Model(id, change) => match idle.as_mut() {
                    Some(run) => core.send(Event::result(
                        id,
                        run.set_model(change).map(|_| serde_json::Value::Null),
                    )),
                    None => session::defer(id, change),
                },
                Action::Session(id, action) => {
                    if idle.is_none() {
                        cancel.cancel();
                        idle = done_rx.recv().await.and_then(finish);
                    }
                    let (resume, reason) = match action {
                        SessionAction::Reload => {
                            core.send(Event::result(
                                id,
                                core.reload(idle.as_mut()).map(|_| serde_json::Value::Null),
                            ));
                            continue;
                        }
                        SessionAction::New => (None, "new"),
                        SessionAction::Resume(n) => (Some(n), "resume"),
                    };
                    core.end(current, reason);
                    match core.new_run(resume, reason) {
                        Ok(run) => {
                            current = run.session_id;
                            idle = Some(run);
                            core.send(Event::result(id, Ok(serde_json::Value::Null)));
                        }
                        Err(e) => core.send(Event::result(id, Err(e))),
                    }
                }
            }
        }
        if idle.is_none() {
            cancel.cancel();
            done_rx.recv().await.and_then(finish);
        }
        core.end(current, "exit");
        tools::spawn::kill_session(0);
        tokio::task::spawn_blocking(hooks::flush).await?;
        Ok(())
    }
}
