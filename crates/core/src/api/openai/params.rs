//! Builds the Responses API request body from a `Session` and the tool list.

use crate::types::{Message, Protocol, Session, Tool, comp_expand};
use serde_json::{Value, json};

pub(crate) fn params(s: &Session, tools: &[Tool]) -> Value {
    let input: Vec<Value> = s.messages.iter().filter_map(|m| Some(match m {
        Message::System(t) => json!({"role": "system", "content": t}),
        Message::User(t) => json!({"role": "user", "content": comp_expand(t)}),
        Message::Agent(t) => json!({"role": "assistant", "content": t}),
        Message::Thinking(t) if t.protocol != Protocol::Openai => return None,
        Message::Thinking(t) => {
            let summary: Vec<Value> = (!t.text.is_empty()).then(|| json!({"type": "summary_text", "text": t.text})).into_iter().collect();
            json!({"type": "reasoning", "id": t.id, "summary": summary, "encrypted_content": t.encrypted})
        }
        Message::ToolCall(c) => json!({"type": "function_call", "call_id": c.id, "name": c.name, "arguments": c.args}),
        Message::ToolOutput(o) => {
            let out = if o.is_error { format!("error: {}", o.output) } else { o.output.clone() };
            if o.images.is_empty() {
                json!({"type": "function_call_output", "call_id": o.call_id, "output": out})
            } else {
                let images = o.images.iter().map(|url| json!({"type": "input_image", "image_url": url}));
                let parts: Vec<Value> = std::iter::once(json!({"type": "input_text", "text": out})).chain(images).collect();
                json!({"type": "function_call_output", "call_id": o.call_id, "output": parts})
            }
        }
        Message::Usage(_) | Message::Note(_) => return None,
    })).collect();
    let tools: Vec<Value> = tools.iter().map(|t| json!({"type": "function", "name": t.name, "description": t.description, "parameters": t.parameters, "strict": false})).collect();
    let mut p = json!({"model": s.model, "input": input, "tools": tools, "store": false, "stream": true, "include": ["reasoning.encrypted_content"]});
    if !s.cache_key.is_empty() {
        p["prompt_cache_key"] = json!(s.cache_key);
    }
    if !s.effort.is_empty() {
        p["reasoning"] = json!({"effort": s.effort, "summary": "auto"});
    }
    p
}
/// A random per-session key, so a session's requests share the prompt cache.
pub(crate) fn cache_key() -> String {
    use std::hash::{BuildHasher, RandomState};
    let (a, b) = (RandomState::new(), RandomState::new());
    format!("tuse-{:016x}{:016x}", a.hash_one(1u8), b.hash_one(2u8))
}
