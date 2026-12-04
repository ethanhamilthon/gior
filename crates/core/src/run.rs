//! One agent session: conversation state, the model/tool loop and logging.

use crate::api::Client;
use crate::replay::with_input;
use crate::tools::spawn;
use crate::types::Chat;
use crate::types::{Event, Message, Session, TurnError, TurnErrorKind};
use crate::{hooks, lua, store};
use serde_json::json;
use std::sync::{Arc, Mutex};
use tokio::sync::mpsc::UnboundedSender;
use tokio_util::sync::CancellationToken;

mod call;

pub struct Run {
    pub client: Arc<Client>,
    pub store: Arc<store::Store>,
    pub vm: Arc<lua::Vm>,
    pub session_id: i64,
    pub session: Session,
    pub tx: UnboundedSender<Event>,
    pub cancel: CancellationToken,
    /// Prompts and spawn notices that came while busy (`Core::inbox`).
    pub inbox: Arc<Mutex<Vec<String>>>,
}

impl Run {
    fn log(&self, kind: &str, data: serde_json::Value) -> Result<(), TurnError> {
        self.store
            .log(self.session_id, kind, data)
            .map_err(|e| TurnError::storage(&format!("log {kind}"), e))
    }

    pub async fn turn(&mut self) -> Result<(), TurnError> {
        let s = &self.session;
        let Some(p) = self
            .store
            .provider(&s.provider)
            .map_err(|e| TurnError::storage("load provider", e))?
            .filter(|_| !s.model.is_empty())
        else {
            return Err(TurnError::new(
                TurnErrorKind::NoModel,
                "no model selected: add a provider with /providers, then pick a model with /models",
            ));
        };
        loop {
            if self.cancel.is_cancelled() {
                return Ok(());
            }
            self.apply_inbox()?;
            self.take_notes();
            let n = self.session.messages.len();
            let tx = self.tx.clone();
            let mut on_event = move |e| {
                tx.send(e).ok();
            };
            tokio::select! {
                res = self.client.run(&p, &mut self.session, &mut on_event) => res?,
                _ = self.cancel.cancelled() => return Ok(()),
            }
            self.snapshot()
                .map_err(|e| TurnError::storage("save response", e))?;
            for msg in &self.session.messages[n..] {
                if let Message::Usage(usage) = msg {
                    self.tx
                        .send(Event::Message {
                            message: Chat::Usage(usage.clone()),
                        })
                        .ok();
                }
            }
            crate::session::update(self);
            let (mut calls, mut texts) = (vec![], vec![]);
            for m in &self.session.messages[n..] {
                match m {
                    Message::Agent(text) => texts.push(text.clone()),
                    Message::ToolCall(call) => calls.push(call.clone()),
                    _ => {}
                }
            }
            for text in texts {
                // Only the final answer (no tool calls after it) reaches the hook.
                if calls.is_empty() {
                    let spawn_list = spawn::ids(self.session_id, true);
                    let data = json!({"text": text, "spawn_list": spawn_list});
                    hooks::emit("agent_message", data);
                }
                self.log("agent_message", json!({"text": text}))?
            }
            if calls.is_empty() {
                // A message that came in during the last answer continues the turn.
                if self.inbox.lock().unwrap().is_empty() {
                    return Ok(());
                }
                continue;
            }
            for call in calls {
                self.log("tool_call_start", json!(call))?;
                let output = self.call_tool(&call).await;
                self.session
                    .messages
                    .push(Message::ToolOutput(output.clone()));
                self.log("tool_call_end", json!(output))?;
                self.tx
                    .send(Event::Message {
                        message: Chat::ToolOutput {
                            call: with_input(call),
                            output,
                        },
                    })
                    .ok();
            }
        }
    }

    fn apply_inbox(&mut self) -> Result<(), TurnError> {
        let mut pending = std::mem::take(&mut *self.inbox.lock().unwrap()).into_iter();
        while let Some(text) = pending.next() {
            if let Err(e) = self.user(text) {
                self.inbox.lock().unwrap().splice(0..0, pending);
                return Err(e);
            }
        }
        Ok(())
    }

    fn user(&mut self, text: String) -> Result<(), TurnError> {
        hooks::emit("user_message", json!({"input": text}));
        self.session.messages.push(Message::User(text.clone()));
        self.tx
            .send(Event::Message {
                message: Chat::User(text.clone()),
            })
            .ok();
        self.log("user_message", json!({"text": text}))
    }
}
