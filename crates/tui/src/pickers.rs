//! The app's pickers: commands (`/`), completes (`#`), files (`@`), sessions, models and efforts,
//! the providers menu, built from the plain `Picker` widget with what choosing each item does.

use crate::modal::Open;
use crate::prefix::Kind;
use crate::widget::{Item, Picker};
use tuse_core::types::{
    Command, Complete, EFFORTS, ModelInfo, PickItem, Provider, SessionInfo, comp_collapse,
};

/// The actions of the `/providers` menu.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Act {
    List,
    New,
    Update,
    Remove,
}

/// What choosing an item does.
#[derive(Clone)]
pub(crate) enum Pick {
    Command(String),
    Complete(String),
    /// A path relative to the working directory.
    File(String),
    Session(i64),
    /// (provider, model): asks for the effort next.
    Model(String, String),
    /// (provider, model, effort).
    Effort(String, String, String),
    /// The key of an item of a `t.pick` question.
    Key(String),
    /// An action of the `/providers` menu.
    Providers(Act),
    /// The provider to update or remove.
    Provider(Act, String),
}

impl Open {
    fn new(title: &str, prefix: Kind, entries: Vec<(Item, Pick)>, trigger: Option<char>) -> Self {
        let (items, picks) = entries.into_iter().unzip();
        let picker = Picker::new(title, prefix, items);
        Self {
            picker,
            picks,
            file_prefix: String::new(),
            trigger,
            reply: None,
        }
    }

    /// The picker of question `id` (`t.pick`).
    pub(crate) fn dialog(id: u64, title: &str, prefix: Kind, items: &[PickItem]) -> Self {
        let it = |i: &PickItem| {
            (
                Item::new(i.label.clone(), &i.desc),
                Pick::Key(i.key.clone()),
            )
        };
        let entries = items.iter().map(it).collect();
        Self {
            reply: Some(id),
            ..Self::new(title, prefix, entries, None)
        }
    }

    /// The `/` picker, opened by a `/` typed in the prompt.
    pub(crate) fn commands(commands: &[Command]) -> Self {
        let it = |c: &Command| {
            let item = Item::new(format!("/{}", c.name), &c.desc);
            (item, Pick::Command(c.name.clone()))
        };
        let entries = commands.iter().map(it).collect();
        Self::new("Commands", Kind::Command, entries, Some('/'))
    }

    pub(crate) fn completes(completes: &[Complete]) -> Self {
        let it = |c: &Complete| {
            let item = Item::new(format!("#{}", c.name), &c.text);
            (item, Pick::Complete(c.name.clone()))
        };
        let entries = completes.iter().map(it).collect();
        Self::new("Completes", Kind::Complete, entries, Some('#'))
    }

    /// The `@` picker: choosing a file inserts `@path`.
    pub(crate) fn files(files: Vec<String>) -> Self {
        let it = |f: String| (Item::new(f.clone(), ""), Pick::File(f));
        let entries = files.into_iter().map(it).collect();
        Self::new("Files", Kind::File, entries, Some('@'))
    }

    pub(crate) fn refresh_files(&mut self) {
        if self.trigger != Some('@') {
            return;
        }
        let prefix = crate::files::prefix(self.picker.query());
        if prefix == self.file_prefix {
            return;
        }
        self.file_prefix = prefix.into();
        let files = crate::files::list(std::path::Path::new("."), prefix);
        let (items, picks) = files
            .into_iter()
            .map(|f| (Item::new(f.clone(), ""), Pick::File(f)))
            .unzip();
        self.picker.replace_items(items);
        self.picks = picks;
    }

    pub(crate) fn sessions(sessions: &[SessionInfo]) -> Self {
        let it = |s: &SessionInfo| {
            let item = Item::new(s.updated_at.clone(), &comp_collapse(&s.title));
            (item, Pick::Session(s.id))
        };
        let entries = sessions.iter().map(it).collect();
        Self::new("Resume session", Kind::Session, entries, None)
    }

    pub(crate) fn models(models: &[ModelInfo]) -> Self {
        let it = |m: &ModelInfo| {
            let pick = Pick::Model(m.provider.clone(), m.id.clone());
            (Item::new(m.id.clone(), &m.provider), pick)
        };
        Self::new("Model", Kind::Model, models.iter().map(it).collect(), None)
    }

    pub(crate) fn efforts(provider: &str, model: &str) -> Self {
        let it = |e: &&str| {
            let pick = Pick::Effort(provider.into(), model.into(), e.to_string());
            (Item::new(e.to_string(), ""), pick)
        };
        let entries = EFFORTS.iter().map(it).collect();
        let title = format!("Effort for {model}");
        Self::new(&title, Kind::Effort, entries, None)
    }

    /// The `/providers` menu.
    pub(crate) fn provider_actions() -> Self {
        let it =
            |(label, desc, act): (&str, &str, Act)| (Item::new(label, desc), Pick::Providers(act));
        let entries = [
            ("List providers", "Show their URLs and protocols", Act::List),
            (
                "New provider",
                "Base URL, API key, name and protocol",
                Act::New,
            ),
            (
                "Update provider",
                "Change its URL, API key or protocol",
                Act::Update,
            ),
            ("Remove provider", "", Act::Remove),
        ];
        Self::new("Providers", Kind::Pick, entries.map(it).into(), None)
    }

    /// The provider to update or remove.
    pub(crate) fn providers(providers: &[Provider], act: Act) -> Self {
        let it = |p: &Provider| {
            let item = Item::new(p.name.clone(), &p.base_url);
            (item, Pick::Provider(act, p.name.clone()))
        };
        let title = if act == Act::Remove {
            "Remove provider"
        } else {
            "Update provider"
        };
        Self::new(title, Kind::Pick, providers.iter().map(it).collect(), None)
    }
}

#[cfg(test)]
#[path = "pickers_tests.rs"]
mod tests;
