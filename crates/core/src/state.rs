//! `Core`: the state `serve` shares with new runs and side requests (`requests.rs`):
//! starting sessions and turns, ending them.

use crate::api::Client;
use crate::config::Config;
use crate::run::Run;
use crate::tools::spawn::Notice;
use crate::types::{Event, Message, Session, TurnError};
use crate::{config, cwd, lua, store};
use anyhow::Result;
use serde_json::json;
use std::sync::{Arc, Mutex};
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender, unbounded_channel};
use tokio_util::sync::CancellationToken;

type Notices = UnboundedReceiver<Notice>;
type Wakes = UnboundedReceiver<()>;

/// A run back from its turn, with the turn's result.
pub(crate) type Done = (Run, Result<(), TurnError>);

/// What `serve` shares with new runs and side requests (`requests.rs`).
pub(crate) struct Core {
    pub store: Arc<store::Store>,
    pub client: Arc<Client>,
    /// Messages for the agent that came while it was busy: prompts and spawn notices.
    pub inbox: Arc<Mutex<Vec<String>>>,
    pub tx: UnboundedSender<Event>,
}

impl Core {
    /// Open the store and attach the client, spawn and note channels.
    pub fn new(cfg: &Config, tx: UnboundedSender<Event>) -> Result<(Core, Notices, Wakes)> {
        crate::events::attach(tx.clone());
        let (notice_tx, notices) = unbounded_channel();
        let (wake_tx, wakes) = unbounded_channel();
        crate::tools::spawn::attach(notice_tx);
        crate::notes::attach(wake_tx);
        let core = Core {
            store: Arc::new(store::Store::open(&cfg.db_path)?),
            client: Arc::new(Client::new(vec![lua::tool()])),
            inbox: Arc::default(),
            tx,
        };
        Ok((core, notices, wakes))
    }

    pub fn send(&self, ev: Event) {
        self.tx.send(ev).ok();
    }

    /// End session `id`: kill its spawns and drop what waits for it.
    pub fn end(&self, id: i64, reason: &str) {
        crate::tools::spawn::kill_session(id);
        self.inbox.lock().unwrap().clear();
        crate::hooks::emit("session_end", json!({"id": id, "reason": reason}));
    }

    /// Run a turn in the background and return its cancellation token.
    pub fn start(&self, mut run: Run, done: UnboundedSender<Done>) -> CancellationToken {
        crate::session::busy();
        run.cancel = CancellationToken::new();
        let cancel = run.cancel.clone();
        tokio::spawn(async move {
            let res = run.turn().await;
            let res = res.and(
                run.save()
                    .map_err(|e| TurnError::storage("save session", e)),
            );
            done.send((run, res)).ok();
        });
        cancel
    }

    /// Notify the client that the turn ended and apply any deferred model change.
    pub fn finish(&self, (mut run, res): Done) -> Option<Run> {
        let interrupted = run.cancel.is_cancelled();
        let error = res.err().filter(|_| !interrupted);
        let pending = if interrupted || error.is_some() {
            std::mem::take(&mut *self.inbox.lock().unwrap())
        } else {
            vec![]
        };
        self.send(Event::Done {
            error,
            interrupted,
            pending,
        });
        crate::session::idle(&mut run).unwrap_or_else(|e| self.error(e));
        Some(run)
    }

    pub fn error(&self, e: impl ToString) {
        self.send(Event::Error {
            error: e.to_string(),
        });
    }

    /// Start a fresh session with the default model, or load a saved one (`resume`) and
    /// replay it; then a waiting model change applies. `reason` goes to `session_start`.
    pub fn new_run(&self, resume: Option<i64>, reason: &str) -> Result<Run> {
        let (session_id, session) = match resume {
            Some(id) => {
                let mut session = self.store.load(id)?;
                session.restore();
                (id, session)
            }
            None => {
                let [provider, model, effort] = self.store.defaults()?;
                let id = self.store.new_session(&cwd()?, &model, &effort)?;
                let messages = vec![Message::System(config::system_prompt())];
                let s = Session {
                    messages,
                    provider,
                    model,
                    effort,
                    ..Default::default()
                };
                (id, s)
            }
        };

        self.send(Event::Session {
            resumed: resume.is_some(),
        });
        let mut run = Run {
            client: self.client.clone(),
            store: self.store.clone(),
            vm: Arc::new(lua::Vm::new(session_id)?),
            session_id,
            session,
            tx: self.tx.clone(),
            cancel: CancellationToken::new(),
            inbox: self.inbox.clone(),
        };
        crate::session::start(&mut run, resume.is_some()).unwrap_or_else(|e| self.error(e));
        run.report_model();
        let s = &run.session;
        let (model, effort, provider) = (&s.model, &s.effort, &s.provider);
        let data = json!({"id": session_id, "model": model, "effort": effort,
            "provider": provider, "cwd": cwd()?, "reason": reason});
        crate::hooks::emit("session_start", data);
        if resume.is_some() {
            run.replay();
        }
        Ok(run)
    }
}
