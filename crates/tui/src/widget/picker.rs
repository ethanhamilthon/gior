//! The picker widget: a title, a single-line query and a list of items filtered by it.
//! It knows nothing of what the items mean: `key` reports the chosen item's index (in
//! the list it was built with) and the owner decides what to do with it.

use super::Editor;
use crate::prefix::Kind;
use crossterm::event::{Event, KeyCode, KeyEvent};

mod view;

/// A list entry: the label, then a one-line description. Both are searched.
pub(crate) struct Item {
    label: String,
    desc: String,
}

impl Item {
    pub(crate) fn new(label: impl Into<String>, desc: &str) -> Self {
        let desc = desc.lines().next().unwrap_or_default().into();
        Self {
            label: label.into(),
            desc,
        }
    }
}

/// What a key did that the picker leaves to its owner.
#[derive(Debug, PartialEq)]
pub(crate) enum Key {
    Edited,
    /// Enter on an item: its index in the items the picker was built with.
    Pick(usize),
    Esc,
    /// Backspace on an empty query.
    Back,
}

pub(crate) struct Picker {
    title: String,
    /// The prefix before the query.
    pub(crate) prefix: Kind,
    items: Vec<Item>,
    input: Editor,
    selected: usize,
}

impl Picker {
    pub(crate) fn new(title: &str, prefix: Kind, items: Vec<Item>) -> Self {
        Self {
            title: title.into(),
            prefix,
            items,
            input: Editor::default(),
            selected: 0,
        }
    }

    pub(crate) fn replace_items(&mut self, items: Vec<Item>) {
        self.items = items;
        self.selected = 0;
    }

    pub(crate) fn set_query(&mut self, query: String) {
        self.input.set(query);
        self.selected = 0;
    }

    pub(crate) fn query(&self) -> &str {
        self.input.value()
    }

    /// Edit the query with a terminal event (typing, or a paste squeezed to one line).
    pub(crate) fn edit(&mut self, ev: &Event) {
        let changed = match ev {
            Event::Paste(text) => {
                let text = text.split_whitespace().collect::<Vec<_>>().join(" ");
                let text = text.replace(char::is_control, "");
                if text.is_empty() {
                    return;
                }
                self.input.insert(&text);
                true
            }
            _ => self.input.edit(ev),
        };
        if changed {
            self.selected = 0;
        }
    }

    /// Up/Down move the selection, Enter picks, Esc and an empty Backspace are the
    /// owner's; everything else edits the query.
    pub(crate) fn key(&mut self, k: &KeyEvent, ev: &Event) -> Key {
        match k.code {
            KeyCode::Up => self.select(true),
            KeyCode::Down => self.select(false),
            KeyCode::Enter => return self.chosen().map_or(Key::Edited, Key::Pick),
            KeyCode::Esc => return Key::Esc,
            KeyCode::Backspace if self.query().is_empty() => return Key::Back,
            _ => self.edit(ev),
        }
        Key::Edited
    }

    pub(crate) fn select(&mut self, up: bool) {
        let n = self.matches().len();
        if n > 0 {
            self.selected = (self.selected + if up { n - 1 } else { 1 }) % n;
        }
    }

    /// Items matching the query, with their index: label matches first, then
    /// description matches, each in list order.
    fn matches(&self) -> Vec<(usize, &Item)> {
        let q = self.query().to_lowercase();
        let (mut by_label, mut by_desc) = (vec![], vec![]);
        for (n, i) in self.items.iter().enumerate() {
            if i.label.to_lowercase().contains(&q) {
                by_label.push((n, i));
            } else if i.desc.to_lowercase().contains(&q) {
                by_desc.push((n, i));
            }
        }
        by_label.extend(by_desc);
        by_label
    }

    /// Whether no item matches the query.
    pub(crate) fn unmatched(&self) -> bool {
        self.matches().is_empty()
    }

    /// The selected match: its index in the items the picker was built with.
    pub(crate) fn chosen(&self) -> Option<usize> {
        self.matches().get(self.selected).map(|(i, _)| *i)
    }
}

#[cfg(test)]
mod tests;
