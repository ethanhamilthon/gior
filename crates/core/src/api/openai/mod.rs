//! OpenAI Responses API: builds the request from a `Session`, streams the SSE reply as
//! `Event`s and turns the completed response into messages.

mod params;
mod stream;

use super::{Client, Turn};
use crate::types::{
    Event, Message, Protocol, Provider, Session, Thinking, ToolCall, TurnError, Usage,
};
use serde_json::Value;

pub(super) async fn run(
    c: &Client,
    p: &Provider,
    s: &mut Session,
    on_event: &mut (dyn FnMut(Event) + Send),
) -> Result<Turn, TurnError> {
    if s.cache_key.is_empty() {
        s.cache_key = params::cache_key(); // saved with the session, kept on resume
    }
    let resp = stream::stream(c, p, s, on_event).await?;
    let mut messages = vec![];
    for item in resp["output"].as_array().into_iter().flatten() {
        let str = |k: &str| item[k].as_str().unwrap_or_default().to_string();
        let texts = |k: &str, sep: &str| {
            let parts = item[k].as_array().into_iter().flatten();
            parts
                .filter_map(|p| p["text"].as_str())
                .collect::<Vec<_>>()
                .join(sep)
        };
        match item["type"].as_str() {
            Some("message") => messages.push(Message::Agent(texts("content", ""))),
            Some("reasoning") => messages.push(Message::Thinking(Thinking {
                id: str("id"),
                text: texts("summary", "\n\n"),
                encrypted: item["encrypted_content"].as_str().map(Into::into),
                protocol: Protocol::Openai,
            })),
            Some("function_call") => messages.push(Message::ToolCall(ToolCall {
                id: str("call_id"),
                name: str("name"),
                args: str("arguments"),
                input: None,
            })),
            _ => {}
        }
    }
    let u = &resp["usage"];
    let n = |v: &Value| v.as_i64().unwrap_or_default();
    let usage = Usage {
        input_tokens: n(&u["input_tokens"]),
        cached_tokens: n(&u["input_tokens_details"]["cached_tokens"]),
        output_tokens: n(&u["output_tokens"]),
        reasoning_tokens: n(&u["output_tokens_details"]["reasoning_tokens"]),
        total_tokens: n(&u["total_tokens"]),
    };
    Ok(Turn {
        messages,
        usage: u
            .as_object()
            .is_some_and(|o| !o.is_empty())
            .then_some(usage),
    })
}
