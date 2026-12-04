//! Completes: named text snippets from the user config (`t.complete.name = text`).
//! Clients insert them into prompts (`#name` in the TUI).

use crate::types::{Complete, is_name_char};
use std::collections::BTreeMap;
use std::sync::Mutex;

static COMPLETES: Mutex<BTreeMap<String, String>> = Mutex::new(BTreeMap::new());

/// The text of complete `name`.
pub fn get(name: &str) -> Option<String> {
    COMPLETES.lock().unwrap().get(name).cloned()
}

/// Add, replace or (with `None`) remove complete `name`.
pub fn set(name: &str, text: Option<String>) -> mlua::Result<()> {
    if name.is_empty() || !name.chars().all(is_name_char) {
        return Err(mlua::Error::runtime(format!(
            "t.complete: invalid name {name:?} (letters, digits, '_' and '-')"
        )));
    }
    let mut all = COMPLETES.lock().unwrap();
    match text {
        Some(text) => all.insert(name.into(), text.trim().into()),
        None => all.remove(name),
    };
    Ok(())
}

/// All completes, sorted by name.
pub fn list() -> Vec<Complete> {
    let all = COMPLETES.lock().unwrap();
    let c = |(name, text): (&String, &String)| Complete {
        name: name.clone(),
        text: text.clone(),
    };
    all.iter().map(c).collect()
}

/// Forget every complete (`/reload`).
pub fn reset() {
    COMPLETES.lock().unwrap().clear();
}
