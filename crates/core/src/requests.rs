//! Dispatch client requests. Only operations that need the idle run reach the turn loop.

use crate::types::{EFFORTS, Event, Request};
use crate::{commands, completes, cwd, dialog, input, run::Run, state::Core};
use anyhow::{Result, anyhow, ensure};
use serde_json::Value;

mod models;
pub use models::{model_args, providers};

pub(crate) enum Action {
    Prompt(String),
    Cancel,
    Model(serde_json::Value, [String; 3]),
    Session(serde_json::Value, SessionAction),
}
pub(crate) enum SessionAction {
    New,
    Reload,
    Resume(i64),
}
#[derive(PartialEq, Eq)]
enum ProviderAction {
    Create,
    Update,
    Remove,
}

impl Core {
    pub(crate) fn dispatch(
        &self,
        req: Request,
        current: i64,
        jobs: &mut tokio::task::JoinSet<()>,
    ) -> Option<Action> {
        let (id, name, action, value) = match req {
            Request::Prompt { text } => return Some(Action::Prompt(text)),
            Request::Cancel => return Some(Action::Cancel),
            Request::Draft { text } => {
                input::report(text);
                return None;
            }
            Request::Ask { id, value } => {
                dialog::answer(id, false, value);
                return None;
            }
            Request::Pick { id, value } => {
                dialog::answer(id, true, value);
                return None;
            }
            Request::Command {
                id,
                name,
                action,
                value,
            } => (id, name, action, value),
        };
        let res = match (name.as_str(), action.as_str()) {
            ("commands", "list") => Ok(serde_json::json!(commands::list())),
            ("completes", "list") => Ok(serde_json::json!(completes::list())),
            ("resume", "list") => cwd()
                .and_then(|wd| self.store.sessions(&wd, current))
                .map(|s| serde_json::json!(s)),
            ("resume", "open") => match value["id"].as_i64() {
                Some(n) => return Some(Action::Session(id, SessionAction::Resume(n))),
                None => Err(anyhow!("resume/open requires an integer id")),
            },
            ("new", "run") => return Some(Action::Session(id, SessionAction::New)),
            ("reload", "run") => return Some(Action::Session(id, SessionAction::Reload)),
            ("model", "list") => {
                self.models(id, jobs);
                return None;
            }
            ("model", "set") => match model_args(&value) {
                Ok(v) => return Some(Action::Model(id, v)),
                Err(e) => Err(e),
            },
            ("provider", "list") => self.provider_list(),
            ("provider", "create") => self.provider(ProviderAction::Create, &value),
            ("provider", "update") => self.provider(ProviderAction::Update, &value),
            ("provider", "remove") => self.provider(ProviderAction::Remove, &value),
            _ => Err(anyhow!("unknown command {name}/{action}")),
        };
        self.send(Event::result(id, res));
        None
    }

    fn provider_list(&self) -> Result<Value> {
        let public = self.store.providers()?.into_iter().map(
            |p| serde_json::json!({"name":p.name,"base_url":p.base_url,"protocol":p.protocol}),
        );
        Ok(Value::Array(public.collect()))
    }
    fn provider(&self, action: ProviderAction, args: &Value) -> Result<Value> {
        let name = args["name"]
            .as_str()
            .ok_or_else(|| anyhow!("provider name required"))?;
        let old = self.store.provider(name)?;
        ensure!(
            action != ProviderAction::Create || old.is_none(),
            "provider {name:?} already exists"
        );
        ensure!(
            action == ProviderAction::Create || old.is_some(),
            "unknown provider {name:?}"
        );
        if action == ProviderAction::Remove {
            self.store.remove_provider(name)?;
            return Ok(Value::String(format!("Removed provider {name}")));
        }
        let mut fields = serde_json::to_value(old.clone().unwrap_or_default())?;
        let given = args.as_object().into_iter().flatten();
        for (k, v) in given.filter(|(_, v)| !v.is_null() && *v != "") {
            fields[k.as_str()] = v.clone();
        }
        let p = crate::settings::parse_provider(name, &fields)
            .map_err(|e| anyhow!("/providers: {e}"))?;
        self.store.add_provider(&p)?;
        Ok(Value::String(match old {
            Some(_) => format!("Updated provider {name}"),
            None => format!("Added provider {name}; pick a model with /models"),
        }))
    }
}

impl Run {
    pub fn report_model(&self) {
        let s = &self.session;
        self.tx
            .send(Event::Model {
                model: s.model.clone(),
                provider: s.provider.clone(),
                effort: s.effort.clone(),
            })
            .ok();
    }
    /// Snapshot the session for `/resume`; the title is the first user message.
    /// A session without user messages is not saved. Queued notes go in first.
    pub fn save(&mut self) -> Result<()> {
        self.take_notes();
        self.snapshot()
    }

    pub(crate) fn snapshot(&self) -> Result<()> {
        let Some(title) = crate::session::title(&self.session) else {
            return Ok(());
        };
        self.store.save(self.session_id, &title, &self.session)
    }

    /// Switch this session's model; it also becomes the default for new sessions.
    /// An empty field keeps the session's value. On error, `t.session()` shows the old one.
    pub fn set_model(&mut self, [provider, model, effort]: [String; 3]) -> Result<()> {
        let res = self.switch(provider, model, effort);
        crate::session::update(self);
        res
    }

    fn switch(&mut self, provider: String, model: String, effort: String) -> Result<()> {
        let s = &self.session;
        let or = |v: String, old: &String| if v.is_empty() { old.clone() } else { v };
        let (provider, model) = (or(provider, &s.provider), or(model, &s.model));
        let effort = or(or(effort, &s.effort), &"medium".into());
        ensure!(!model.is_empty(), "no model selected: set the model too");
        ensure!(
            EFFORTS.contains(&effort.as_str()),
            "unknown effort {effort:?}"
        );
        ensure!(
            self.store.provider(&provider)?.is_some(),
            "unknown provider {provider:?}"
        );
        self.store
            .set_model(self.session_id, &provider, &model, &effort)?;
        let text = format!("Model: {model} ({effort}) via {provider}");
        let s = &mut self.session;
        (s.provider, s.model, s.effort) = (provider, model, effort);
        self.report_model();
        self.save()?;
        self.tx.send(Event::Info { text }).ok();
        Ok(())
    }
}

#[cfg(test)]
#[path = "requests_tests.rs"]
mod tests;
