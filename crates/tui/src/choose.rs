//! Applying a picker choice: run a command, insert a complete or a file, resume a session,
//! pick a model and then its effort, or a `/providers` action.

use crate::Tui;
use crate::modal::{Modal, Open};
use crate::pickers::{Act, Pick};
use tuse_core::types::Request;

impl Tui {
    /// Enter on item `i` of the open picker: the trigger is removed and the item applied.
    pub(crate) fn choose(&mut self, i: usize) -> bool {
        let Some(Modal::Pick(mut open)) = self.modal.take() else {
            return true;
        };
        if let Pick::File(path) = &open.picks[i]
            && path.ends_with('/')
        {
            open.picker.set_query(path.clone());
            open.refresh_files();
            self.modal = Some(open.into());
            return true;
        }
        if open.trigger.is_some() {
            self.input.backspace();
        }
        match open.picks[i].clone() {
            Pick::Command(name) if name == "quit" => return false,
            Pick::Command(name) => {
                self.run_command(name);
                return true;
            }
            Pick::Complete(name) => {
                self.insert(&format!("#{name} "));
                return true;
            }
            Pick::File(path) => {
                self.insert(&format!("@{path} "));
                return true;
            }
            Pick::Session(id) => self.command("resume", "open", serde_json::json!({"id":id})),
            Pick::Key(key) => {
                let id = open.reply.expect("a key comes from a question");
                self.tx
                    .send(Request::Pick {
                        id,
                        value: Some(key),
                    })
                    .ok();
                return true;
            }
            Pick::Model(p, m) => {
                self.modal = Some(Open::efforts(&p, &m).into());
                return true;
            }
            Pick::Effort(provider, model, effort) => self.command(
                "model",
                "set",
                serde_json::json!({"provider":provider,"model":model,"effort":effort}),
            ),
            Pick::Providers(act) => {
                self.provider_action(act);
                return true;
            }
            Pick::Provider(Act::Remove, name) => {
                self.command("provider", "remove", serde_json::json!({"name":name}))
            }
            Pick::Provider(_, name) => {
                let old = self.providers.iter().find(|p| p.name == name).cloned();
                self.form_start(old);
                return true;
            }
        };

        true
    }

    /// An action of the `/providers` menu, on the providers it was opened with.
    fn provider_action(&mut self, act: Act) {
        if self.providers.is_empty() && act != Act::New {
            return self.info("No providers: add one with New provider");
        }
        match act {
            Act::New => self.form_start(None),
            Act::List => {
                let w = self
                    .providers
                    .iter()
                    .map(|p| p.name.len())
                    .max()
                    .unwrap_or(0);
                let rows = self.providers.iter().map(|p| {
                    let (name, url, protocol) = (&p.name, &p.base_url, p.protocol.as_str());
                    format!("{name:w$}  {url}  {protocol}")
                });
                let text = ["Providers".to_string()].into_iter().chain(rows);
                self.info(&text.collect::<Vec<_>>().join("\n"));
            }
            _ => self.modal = Some(Open::providers(&self.providers, act).into()),
        }
    }
}
