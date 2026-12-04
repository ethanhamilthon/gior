//! Stream a Responses API reply: emit its deltas as `Event`s and return the completed
//! response object.

use super::params;
use crate::api::{Client, errors::ResponseContext, sse};
use crate::types::Chat;
use crate::types::{Event, Provider, Session, ToolCall, TurnError, TurnErrorKind};
use serde_json::Value;
use std::collections::HashMap;

pub(super) async fn stream(
    c: &Client,
    p: &Provider,
    s: &Session,
    on_event: &mut (dyn FnMut(Event) + Send),
) -> Result<Value, TurnError> {
    let mut ctx = ResponseContext::new(p, &s.model);
    let req = c.request(p, reqwest::Method::POST, "responses");
    let mut events = sse::open(req, &params::params(s, &c.tools), &mut ctx).await?;
    // Output item id -> call_id of streaming function calls.
    let mut calls: HashMap<String, String> = HashMap::new();
    while let Some(ev) = events.next(&ctx).await {
        let (event_type, mut data) = ev?;
        let delta = || data["delta"].as_str().unwrap_or_default().to_string();
        match event_type.as_str() {
            "response.output_text.delta" => on_event(Event::Message {
                message: Chat::AgentDelta(delta()),
            }),
            "response.reasoning_summary_text.delta" => on_event(Event::Message {
                message: Chat::ThinkingDelta(delta()),
            }),
            // Summary parts are separate paragraphs; the deltas carry no separator.
            "response.reasoning_summary_part.added" if data["summary_index"].as_i64() > Some(0) => {
                on_event(Event::Message {
                    message: Chat::ThinkingDelta("\n\n".into()),
                })
            }
            "response.output_item.added" if data["item"]["type"] == "function_call" => {
                let item = &data["item"];
                let call = ToolCall {
                    id: item["call_id"].as_str().unwrap_or_default().into(),
                    name: item["name"].as_str().unwrap_or_default().into(),
                    ..Default::default()
                };
                calls.insert(
                    item["id"].as_str().unwrap_or_default().into(),
                    call.id.clone(),
                );
                on_event(Event::Message {
                    message: Chat::ToolCall(call),
                });
            }
            // Only the new text is sent: re-sending the whole call per token is O(n²).
            "response.function_call_arguments.delta" => {
                let id = data["item_id"].as_str().unwrap_or_default();
                let id = calls.get(id).cloned().unwrap_or_default();
                on_event(Event::Message {
                    message: Chat::ToolCallDelta { id, delta: delta() },
                });
            }
            "response.completed" if data["response"].is_object() => {
                return Ok(data["response"].take());
            }
            "response.completed" => {
                return Err(ctx.error(
                    TurnErrorKind::InvalidResponse,
                    "Completed event is missing a response object",
                ));
            }
            "response.incomplete" => {
                let response = &data["response"];
                let reason = response["incomplete_details"]["reason"].as_str();
                let message = reason.map_or_else(
                    || "Response incomplete".into(),
                    |r| format!("Response incomplete: {r}"),
                );
                return Err(ctx.provider(response, &data, &message));
            }
            "response.failed" => {
                return Err(ctx.provider(&data["response"], &data, "Response failed"));
            }
            "error" => return Err(ctx.provider(&data, &data, "Provider stream error")),
            _ => {}
        }
    }
    Err(ctx.error(
        TurnErrorKind::InvalidResponse,
        "Stream ended without a completed response",
    ))
}

#[cfg(test)]
#[path = "stream_tests.rs"]
mod tests;
