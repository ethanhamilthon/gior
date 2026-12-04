//! Tuse headless client: JSON-RPC 2.0 over stdio, one message per line.
//! Commands receive their actual result as a JSON-RPC response; other events are notifications.

use serde_json::{Map, Value, json};
use std::io::Write;
use tokio::io::{AsyncBufReadExt, BufReader};
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender};
use tokio::task::JoinHandle;
use tuse_core::types::{Event, Request};

const METHODS: [&str; 6] = ["prompt", "cancel", "command", "draft", "ask", "pick"];

/// Parse one input line. Returns the request for the core (if valid) and the
/// reply to write back (`None` for notifications, i.e. messages without `id`).
pub fn parse(line: &str) -> (Option<Request>, Option<Value>) {
    let fail = |id: Value, code: i64, msg: String| {
        let error = json!({"code": code, "message": msg});
        Some(json!({"jsonrpc": "2.0", "id": id, "error": error}))
    };
    let msg: Value = match serde_json::from_str(line) {
        Ok(v) => v,
        Err(e) => return (None, fail(Value::Null, -32700, format!("parse error: {e}"))),
    };
    let id = msg.get("id").cloned();
    if id
        .as_ref()
        .is_some_and(|v| !v.is_string() && !v.is_number() && !v.is_null())
    {
        return (None, fail(Value::Null, -32600, "invalid request id".into()));
    }
    let reply_err = |code, m: String| match &id {
        Some(id) => fail(id.clone(), code, m),
        None => None,
    };
    let Some(method) = msg.get("method").and_then(Value::as_str) else {
        return (
            None,
            fail(id.unwrap_or_default(), -32600, "missing method".into()),
        );
    };
    if !METHODS.contains(&method) {
        return (
            None,
            reply_err(-32601, format!("unknown method {method:?}")),
        );
    }
    let mut params = match msg.get("params") {
        None | Some(Value::Null) => Map::new(),
        Some(Value::Object(p)) => p.clone(),
        Some(_) => return (None, reply_err(-32602, "params must be an object".into())),
    };
    if method == "command" {
        // Distinguish an explicit JSON-RPC null ID from a notification.
        let core_id = match id.as_ref() {
            Some(Value::Null) => json!({}),
            Some(id) => id.clone(),
            None => Value::Null,
        };
        params.insert("id".into(), core_id);
    }
    params.insert("type".into(), method.into());
    match serde_json::from_value::<Request>(Value::Object(params)) {
        Ok(req) => {
            let ok = id
                .filter(|_| method != "command")
                .map(|id| json!({"jsonrpc": "2.0", "id": id, "result": null}));
            (Some(req), ok)
        }
        Err(e) => (None, reply_err(-32602, format!("invalid params: {e}"))),
    }
}

fn send(v: &Value) {
    let mut out = std::io::stdout().lock();
    writeln!(out, "{v}").and_then(|_| out.flush()).ok();
}

fn emit(ev: &Event) {
    use tuse_core::types::Outcome;
    if let Event::Result { id, outcome } = ev {
        if !id.is_null() {
            let id = if id.is_object() { &Value::Null } else { id };
            send(&match outcome {
                Outcome::Error { error } => {
                    json!({"jsonrpc":"2.0","id":id,"error":{"code":-32000,"message":error}})
                }
                Outcome::Value { value } => json!({"jsonrpc":"2.0","id":id,"result":value}),
            });
        }
    } else {
        send(&notification(ev));
    }
}
fn notification(ev: &Event) -> Value {
    json!({"jsonrpc": "2.0", "method": "event", "params": ev})
}

/// Serve stdio until stdin ends, then let the core finish (`core`) and send every event
/// it still emits.
pub async fn run(
    tx: UnboundedSender<Request>,
    mut rx: UnboundedReceiver<Event>,
    mut core: JoinHandle<anyhow::Result<()>>,
) -> anyhow::Result<()> {
    let mut lines = BufReader::new(tokio::io::stdin()).lines();
    let mut input = Some(tx);
    loop {
        tokio::select! {
            res = &mut core => {
                while let Ok(ev) = rx.try_recv() { emit(&ev); }
                return res?;
            },
            ev = rx.recv() => match ev {
                Some(ev) => emit(&ev), None => return core.await?,
            },
            line = lines.next_line(), if input.is_some() => match line? {
                None => { input.take(); } // drain accepted work and any remaining events
                Some(l) if l.trim().is_empty() => {}
                Some(l) => {
                    let (req, reply) = parse(&l);
                    if let Some(req) = req { input.as_ref().unwrap().send(req).ok(); }
                    if let Some(reply) = reply { send(&reply); }
                }
            },
        }
    }
}

#[cfg(test)]
#[path = "rpc_tests.rs"]
mod tests;
