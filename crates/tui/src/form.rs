//! The `/providers` form: asks for the base URL, the API key, a name and the protocol, each
//! with an `Ask`, then sends `/providers {base_url, api_key, name, protocol}` to the core.
//! Updating a provider skips the name, and an empty answer keeps the value.
//! The prompt draft is left alone.

use crate::Tui;
use crate::modal::{Ask, Modal, Then};
use crate::prefix::Kind;
use serde_json::{Map, Value};
use tuse_core::types::{Provider, Request};

/// The questions: the field, a title and whether the answer is a secret.
const STEPS: [(&str, &str, bool); 4] = [
    ("base_url", "Base URL", false),
    ("api_key", "API key", true),
    ("name", "Name", false),
    ("protocol", "Protocol: openai or anthropic", false),
];

/// The answers so far; `old` is the provider being updated, if any.
pub(crate) struct Form {
    pub old: Option<Provider>,
    pub answers: Vec<String>,
}

impl Form {
    fn steps(&self) -> Vec<(&'static str, &'static str, bool)> {
        let skip = |s: &&(&str, &str, bool)| self.old.is_none() || s.0 != "name";
        STEPS.iter().filter(skip).copied().collect()
    }

    /// The title of the next question: for an update, with the value an empty answer keeps.
    fn title(&self) -> (String, bool) {
        let (field, title, masked) = self.steps()[self.answers.len()];
        let Some(old) = &self.old else {
            return (title.into(), masked);
        };
        let now = match field {
            "base_url" => format!("now {}; ", old.base_url),
            "protocol" => format!("now {}; ", old.protocol.as_str()),
            _ => String::new(),
        };
        (
            format!("{title} for {} ({now}empty keeps it)", old.name),
            masked,
        )
    }

    /// The `/providers` arguments once every question is answered.
    fn args(self) -> Value {
        let mut args = Map::new();
        if let Some(old) = &self.old {
            args.insert("name".into(), old.name.clone().into());
        }
        let fields = self.steps().into_iter().map(|s| s.0.to_string());
        args.extend(fields.zip(self.answers.into_iter().map(Value::String)));
        Value::Object(args)
    }
}

impl Tui {
    /// Ask for a new provider, or for changes to `old`.
    pub(crate) fn form_start(&mut self, old: Option<Provider>) {
        self.form_step(Form {
            old,
            answers: vec![],
        });
    }

    fn form_step(&mut self, form: Form) {
        let (title, masked) = form.title();
        let ask = Ask::new(&title, Kind::User, masked, Then::Provider(form));
        self.modal = Some(Modal::Ask(ask));
    }

    /// Enter in an ask: answer `t.ask`, run a command with its argument, or keep a `/providers`
    /// answer (one word, or empty for an update) and after the last one send `/providers`.
    pub(crate) fn ask_submit(&mut self) {
        let Some(Modal::Ask(ask)) = self.modal.take() else {
            return;
        };
        if let Then::Reply(id) = ask.then {
            let value = Some(ask.editor.value().to_string());
            self.tx.send(Request::Ask { id, value }).ok();
            return;
        }
        let text = ask.editor.value().trim().to_string();
        if let (Then::Command(name), false) = (&ask.then, text.is_empty()) {
            let (name, args) = (name.clone(), Value::String(text));
            self.command(&name, "run", args);
            return;
        }
        let updating = matches!(&ask.then, Then::Provider(f) if f.old.is_some());
        if (text.is_empty() && !updating) || text.contains(char::is_whitespace) {
            self.modal = Some(Modal::Ask(ask));
            return;
        }
        let Then::Provider(mut form) = ask.then else {
            return;
        };
        form.answers.push(text);
        if form.answers.len() < form.steps().len() {
            return self.form_step(form);
        }
        let action = if updating { "update" } else { "create" };
        self.command("provider", action, form.args());
    }
}

#[cfg(test)]
#[path = "form_tests.rs"]
mod tests;
