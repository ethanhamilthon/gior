//! Running commands: custom ones in their Lua VM, and any command called from Lua
//! (`t.command.new()`), which goes where a typed one would.

use super::{CUSTOM, RESERVED, is_custom};
use crate::types::{Event, Request};
use anyhow::{Result, anyhow};
use mlua::{LuaSerdeExt, serde::SerializeOptions};
use serde_json::Value;
use std::sync::Mutex;
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender, unbounded_channel};

type Ready = (UnboundedSender<Request>, Option<UnboundedReceiver<Request>>);

/// Where commands called from Lua go: the core's own request queue. It exists before the
/// core runs, so commands called by the user config wait for it.
static READY: Mutex<Option<Ready>> = Mutex::new(None);

/// The request queue for `serve`: the one commands were queued in, or a fresh one.
pub fn channel() -> (UnboundedSender<Request>, UnboundedReceiver<Request>) {
    let mut ready = READY.lock().unwrap();
    if let Some((tx, rx)) = ready.as_mut()
        && let Some(rx) = rx.take()
    {
        return (tx.clone(), rx);
    }
    let (tx, rx) = unbounded_channel();
    *ready = Some((tx.clone(), None));
    (tx, rx)
}

/// Run command `name` from Lua as if typed: a custom one right here (its prompt goes to the
/// agent), a built-in one by the core, a client one (`quit`) by the client.
pub fn call(name: &str, args: Value) -> Result<()> {
    let req = if is_custom(name) {
        match run(name, &args)? {
            Some(text) => Request::Prompt { text },
            None => return Ok(()),
        }
    } else if RESERVED.contains(&name)
        || (args.is_null() && matches!(name, "models" | "providers" | "resume"))
    {
        crate::events::send(Event::ClientAction {
            name: name.into(),
            args,
        });
        return Ok(());
    } else {
        let (name, action) = match name {
            "models" => ("model", "set"),
            "providers" => (
                "provider",
                if args["remove"] == true {
                    "remove"
                } else if crate::store::Store::configured()?
                    .provider(args["name"].as_str().unwrap_or_default())?
                    .is_some()
                {
                    "update"
                } else {
                    "create"
                },
            ),
            n => (n, "run"),
        };
        Request::Command {
            id: Value::Null,
            name: name.into(),
            action: action.into(),
            value: args,
        }
    };
    match queue(req) {
        true => Ok(()),
        false => Err(anyhow!("/{name}: the core is not running")),
    }
}

/// Send `req` to the core's request queue; false if the core is gone.
fn queue(req: Request) -> bool {
    let mut ready = READY.lock().unwrap();
    let (tx, _) = ready.get_or_insert_with(|| {
        let (tx, rx) = unbounded_channel();
        (tx, Some(rx))
    });
    tx.send(req).is_ok()
}

/// Run custom command `name` with `args`; returns the prompt to send, if any.
pub fn run(name: &str, args: &Value) -> Result<Option<String>> {
    let all = CUSTOM.lock().unwrap();
    let found = all.iter().find(|c| c.name == name);
    let (vm, f) = found
        .map(|c| (c.vm.clone(), c.f.clone()))
        .ok_or_else(|| anyhow!("unknown command {name:?}"))?;
    drop(all); // the command may register commands itself
    let nil = SerializeOptions::new().serialize_unit_to_null(false);
    let out = vm
        .to_value_with(args, nil)
        .and_then(|args| f.call::<Option<String>>(args))
        .map_err(|e| anyhow!("/{name} failed: {e}"))?;
    Ok(out.filter(|s| !s.trim().is_empty()))
}

/// Start a custom command request on its own: it may wait for the user's answers
/// (`t.pick`, `t.ask`), which the serve loop must keep receiving. Its prompt, if any, comes
/// back through `ready`. Other requests are given back.
pub fn start(
    jobs: &mut tokio::task::JoinSet<()>,
    req: Request,
    ready: UnboundedSender<Request>,
    events: UnboundedSender<Event>,
) -> Option<Request> {
    let Request::Command {
        id,
        name,
        action,
        value,
    } = req
    else {
        return Some(req);
    };
    if action != "run" || !is_custom(&name) {
        return Some(Request::Command {
            id,
            name,
            action,
            value,
        });
    }
    jobs.spawn(async move {
        let res = tokio::task::spawn_blocking(move || run(&name, &value)).await;
        let res = res
            .map_err(anyhow::Error::from)
            .and_then(|r| r)
            .and_then(|prompt| {
                if let Some(text) = prompt {
                    ready.send(Request::Prompt { text })?;
                }
                Ok(Value::Null)
            });
        events.send(Event::result(id, res)).ok();
    });
    None
}
