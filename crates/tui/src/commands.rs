//! Correlate command results with the UI action that requested them.
use crate::{Tui, context::context_lines, modal::Open};
use serde_json::Value;
use tuse_core::types::{Command, ModelInfo, Outcome, Request, SessionInfo};
impl Tui {
    pub(crate) fn command(&mut self, name: &str, action: &str, value: Value) {
        self.next_id += 1;
        let id = self.next_id;
        self.requests.insert(id, (name.into(), action.into()));
        self.tx
            .send(Request::Command {
                id: id.into(),
                name: name.into(),
                action: action.into(),
                value,
            })
            .ok();
    }
    pub(crate) fn result(&mut self, id: Value, outcome: Outcome) {
        let req = id.as_u64().and_then(|id| self.requests.remove(&id));
        match outcome {
            Outcome::Error { error } => self.error(&error),
            Outcome::Value { value } => {
                if let Some((name, action)) = req
                    && let Err(e) = self.apply(&name, &action, value)
                {
                    self.error(&e.to_string());
                }
            }
        }
    }
    pub(crate) fn apply(
        &mut self,
        name: &str,
        action: &str,
        value: Value,
    ) -> serde_json::Result<()> {
        match (name, action) {
            ("commands", "list") => {
                self.commands = serde_json::from_value(value)?;
                for (name, desc) in [("quit", "Exit Tuse"), ("context", "Show context and model")] {
                    self.commands.push(Command {
                        name: name.into(),
                        desc: desc.into(),
                        arg: None,
                    });
                }
            }
            ("resume", "list") => {
                let sessions: Vec<SessionInfo> = serde_json::from_value(value)?;
                if sessions.is_empty() {
                    self.info("No sessions to resume")
                } else {
                    self.open(Open::sessions(&sessions).into());
                }
            }
            ("model", "list") => {
                let models: Vec<ModelInfo> = serde_json::from_value(value)?;
                if models.is_empty() {
                    self.info("No models found")
                } else {
                    self.open(Open::models(&models).into());
                }
            }
            ("provider", "list") => {
                self.providers = serde_json::from_value(value)?;
                self.open(Open::provider_actions().into());
            }
            ("completes", "list") => {
                self.completes = serde_json::from_value(value)?;
                let at = self.input.cursor();
                if at > 0
                    && self.input.value().chars().nth(at - 1) == Some('#')
                    && !self.completes.is_empty()
                    && self.modal.is_none()
                {
                    self.modal = Some(Open::completes(&self.completes).into());
                }
            }
            ("reload", "run") => {
                self.info("Reloaded");
            }
            _ => {
                if let Some(text) = value.as_str() {
                    self.info(text)
                }
            }
        };
        Ok(())
    }
    pub(crate) fn context(&mut self) {
        let [model, effort, provider] = &self.model;
        self.printed.extend(context_lines(
            &self.usage,
            self.last_context,
            model,
            effort,
            provider,
            self.frame,
        ));
    }
}
