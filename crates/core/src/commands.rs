//! Slash commands: the built-in ones and custom ones registered from Lua with
//! `t.command.name = fn` (or `{run = fn, desc = text, arg = name}`). A custom command runs
//! `fn(args)` (any value from Lua, nil if none); if it returns a string, that string is sent
//! to the agent as a prompt. A function with a parameter takes an argument named after it
//! (`function(path)`), which clients ask for when it is run.

use crate::types::Command;
use mlua::{Function, Lua};
use std::sync::Mutex;

const BUILTIN: &[(&str, &str)] = &[
    ("new", "Start a new session"),
    ("resume", "Resume a previous session"),
    ("models", "Pick the model and reasoning effort"),
    (
        "reload",
        "Run the config again and restart the agent's Lua VM",
    ),
    ("providers", "List, add, update or remove providers"),
];
/// Names clients may reserve for themselves (the TUI's `/quit`).
const RESERVED: &[&str] = &["quit", "context"];

struct Custom {
    name: String,
    desc: String,
    arg: Option<String>,
    /// Keeps the VM that owns `f` alive (the config VM is dropped after loading).
    vm: Lua,
    f: Function,
}

static CUSTOM: Mutex<Vec<Custom>> = Mutex::new(Vec::new());

mod run;
#[cfg(test)]
pub use run::run;
pub use run::{call, channel, start};
/// Whether there is a command `name`: built-in, client or custom.
pub fn exists(name: &str) -> bool {
    BUILTIN.iter().any(|(n, _)| *n == name) || RESERVED.contains(&name) || is_custom(name)
}

/// A custom command name must be one word and not a built-in one.
fn check(name: &str) -> mlua::Result<()> {
    let taken = BUILTIN.iter().any(|(n, _)| *n == name) || RESERVED.contains(&name);
    if name.is_empty() || name.contains(char::is_whitespace) || name.starts_with('/') {
        return Err(mlua::Error::runtime(format!(
            "t.command: invalid name {name:?} (one word, without '/')"
        )));
    }
    if taken {
        return Err(mlua::Error::runtime(format!(
            "t.command: /{name} is a built-in command"
        )));
    }
    Ok(())
}

/// Remove custom command `name` (nothing happens if there is none).
pub fn remove(name: &str) -> mlua::Result<()> {
    check(name)?;
    CUSTOM.lock().unwrap().retain(|c| c.name != name);
    Ok(())
}

/// Register (or replace) a custom command; `arg` names its argument, if it takes one.
pub fn register(
    vm: &Lua,
    name: String,
    f: Function,
    desc: Option<String>,
    arg: Option<String>,
) -> mlua::Result<()> {
    check(&name)?;
    let desc = desc.unwrap_or_else(|| "Custom command".into());
    let mut all = CUSTOM.lock().unwrap();
    all.retain(|c| c.name != name);
    all.push(Custom {
        name,
        desc,
        arg,
        vm: vm.clone(),
        f,
    });
    Ok(())
}

/// Forget every custom command (`/reload`).
pub fn reset() {
    CUSTOM.lock().unwrap().clear();
}

/// Built-in commands followed by the custom ones.
pub fn list() -> Vec<Command> {
    let cmd = |name: &str, desc: &str, arg: &Option<String>| Command {
        name: name.into(),
        desc: desc.into(),
        arg: arg.clone(),
    };
    let mut out: Vec<Command> = BUILTIN.iter().map(|(n, d)| cmd(n, d, &None)).collect();
    let custom = CUSTOM.lock().unwrap();
    out.extend(custom.iter().map(|c| cmd(&c.name, &c.desc, &c.arg)));
    out
}

pub fn is_custom(name: &str) -> bool {
    CUSTOM.lock().unwrap().iter().any(|c| c.name == name)
}
