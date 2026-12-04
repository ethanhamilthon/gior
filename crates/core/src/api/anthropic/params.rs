//! Builds the Messages API request body. Roles must alternate, so blocks of one role in
//! a row share a message: thinking, text and tool calls make one assistant message, tool
//! results (and a queued prompt after them) one user message.

use super::REDACTED;
use crate::types::{Message, Protocol, Session, Tool, ToolOutput, comp_expand};
use serde_json::{Value, json};

/// Room for the reply, thinking included; the API requires a limit.
const MAX_TOKENS: u32 = 32000;

pub(super) fn params(s: &Session, tools: &[Tool]) -> Value {
    let mut system = vec![];
    let mut messages: Vec<Value> = vec![];
    for m in &s.messages {
        let (role, block) = match m {
            Message::System(t) => {
                system.push(text(t));
                continue;
            }
            Message::User(t) if !t.is_empty() => ("user", text(&comp_expand(t))),
            Message::Agent(t) if !t.is_empty() => ("assistant", text(t)),
            Message::Thinking(t) if t.protocol == Protocol::Anthropic && t.encrypted.is_some() => {
                let block = if t.id == REDACTED {
                    json!({"type": "redacted_thinking", "data": t.encrypted})
                } else {
                    json!({"type": "thinking", "thinking": t.text, "signature": t.encrypted})
                };
                ("assistant", block)
            }
            Message::ToolCall(c) => {
                let input = serde_json::from_str::<Value>(&c.args)
                    .ok()
                    .filter(Value::is_object);
                let input = input.unwrap_or_else(|| json!({}));
                (
                    "assistant",
                    json!({"type": "tool_use", "id": c.id, "name": c.name, "input": input}),
                )
            }
            Message::ToolOutput(o) => ("user", tool_result(o)),
            _ => continue,
        };
        match messages.last_mut() {
            Some(last) if last["role"] == role => {
                last["content"].as_array_mut().unwrap().push(block)
            }
            _ => messages.push(json!({"role": role, "content": [block]})),
        }
    }
    // Cache the prompt up to the end: the next request reads it back.
    let cache = json!({"type": "ephemeral"});
    if let Some(block) = system.last_mut() {
        block["cache_control"] = cache.clone();
    }
    if let Some(block) = messages
        .last_mut()
        .and_then(|m| m["content"].as_array_mut()?.last_mut())
    {
        block["cache_control"] = cache;
    }
    let tools: Vec<Value> = tools
        .iter()
        .map(
            |t| json!({"name": t.name, "description": t.description, "input_schema": t.parameters}),
        )
        .collect();
    let mut p =
        json!({"model": s.model, "max_tokens": MAX_TOKENS, "messages": messages, "stream": true});
    if !system.is_empty() {
        p["system"] = json!(system);
    }
    if !tools.is_empty() {
        p["tools"] = json!(tools);
    }
    if !s.effort.is_empty() {
        p["thinking"] = json!({"type": "adaptive"});
        p["output_config"] = json!({"effort": s.effort});
    }
    p
}

fn text(t: &str) -> Value {
    json!({"type": "text", "text": t})
}

fn tool_result(o: &ToolOutput) -> Value {
    let text = (!o.output.is_empty()).then(|| text(&o.output));
    let content: Vec<Value> = text
        .into_iter()
        .chain(o.images.iter().filter_map(|u| image(u)))
        .collect();
    json!({"type": "tool_result", "tool_use_id": o.call_id, "content": content, "is_error": o.is_error})
}

/// A `data:<media type>;base64,<data>` URL as an image block.
fn image(url: &str) -> Option<Value> {
    let (media_type, data) = url.strip_prefix("data:")?.split_once(";base64,")?;
    Some(
        json!({"type": "image", "source": {"type": "base64", "media_type": media_type, "data": data}}),
    )
}
