//! Anthropic Messages API: builds the request from a `Session` (roles merged, tool results
//! as user blocks), streams the SSE reply as `Event`s and collects its content blocks.
//! Thinking blocks keep their signature in `Thinking::encrypted`; a redacted one is marked
//! by the `REDACTED` id and keeps its data there.

mod params;
mod stream;

use super::Turn;
use crate::types::{Message, ToolCall, Usage};
use serde_json::{Map, Value};

/// `Thinking::id` of a `redacted_thinking` block.
const REDACTED: &str = "redacted";

pub(super) use stream::stream as run;

/// Usage counts are cumulative: a later event replaces the earlier numbers.
fn add_usage(usage: &mut Map<String, Value>, v: &Value) {
    let numbers = v
        .as_object()
        .into_iter()
        .flatten()
        .filter(|(_, n)| n.is_number());
    usage.extend(numbers.map(|(k, n)| (k.clone(), n.clone())));
}

/// The kept blocks as messages (a call without arguments gets `{}`) and our `Usage`.
fn turn(blocks: Vec<Option<Message>>, usage: &Map<String, Value>) -> Turn {
    let messages = (blocks.into_iter().flatten())
        .filter(|m| !matches!(m, Message::Agent(t) if t.is_empty()))
        .map(|m| match m {
            Message::ToolCall(c) if c.args.trim().is_empty() => Message::ToolCall(ToolCall {
                args: "{}".into(),
                ..c
            }),
            m => m,
        })
        .collect();
    let n = |k: &str| usage.get(k).and_then(Value::as_i64).unwrap_or_default();
    // `input_tokens` leaves out the cache; ours includes it.
    let cached = n("cache_read_input_tokens");
    let input = n("input_tokens") + cached + n("cache_creation_input_tokens");
    let output = n("output_tokens");
    let usage = (!usage.is_empty()).then_some(Usage {
        input_tokens: input,
        cached_tokens: cached,
        output_tokens: output,
        reasoning_tokens: 0,
        total_tokens: input + output,
    });
    Turn { messages, usage }
}

#[cfg(test)]
mod params_tests;
#[cfg(test)]
mod stream_tests;
