//! Stream a Messages API reply: emit its deltas as `Event`s and collect the content
//! blocks (by their `index`) into messages, plus the usage.

use super::{REDACTED, add_usage, params, turn};
use crate::api::{Client, Turn, errors::ResponseContext, sse};
use crate::types::Chat;
use crate::types::{Event, Message, Protocol, Provider, Session, Thinking, ToolCall};
use crate::types::{TurnError, TurnErrorKind};
use serde_json::{Map, Value};

pub(in crate::api) async fn stream(
    c: &Client,
    p: &Provider,
    s: &Session,
    on_event: &mut (dyn FnMut(Event) + Send),
) -> Result<Turn, TurnError> {
    let mut ctx = ResponseContext::new(p, &s.model);
    let req = c.request(p, reqwest::Method::POST, "messages");
    let mut events = sse::open(req, &params::params(s, &c.tools), &mut ctx).await?;
    // Content blocks by index; `None` for kinds we do not keep.
    let mut blocks: Vec<Option<Message>> = vec![];
    let mut usage = Map::new();
    let mut stop = None;
    while let Some(ev) = events.next(&ctx).await {
        let (kind, data) = ev?;
        let index = data["index"].as_u64().unwrap_or_default() as usize;
        let str = |v: &Value| v.as_str().unwrap_or_default().to_string();
        match kind.as_str() {
            "message_start" => add_usage(&mut usage, &data["message"]["usage"]),
            "content_block_start" => {
                let b = &data["content_block"];
                let block = match b["type"].as_str().unwrap_or_default() {
                    "text" => Some(Message::Agent(str(&b["text"]))),
                    "thinking" => {
                        // Thinking blocks are separate paragraphs, like summary parts.
                        if blocks
                            .iter()
                            .flatten()
                            .any(|m| matches!(m, Message::Thinking(_)))
                        {
                            on_event(Event::Message {
                                message: Chat::ThinkingDelta("\n\n".into()),
                            });
                        }
                        Some(thinking(String::new(), str(&b["thinking"]), None))
                    }
                    "redacted_thinking" => Some(thinking(
                        REDACTED.into(),
                        String::new(),
                        Some(str(&b["data"])),
                    )),
                    "tool_use" => {
                        let call = ToolCall {
                            id: str(&b["id"]),
                            name: str(&b["name"]),
                            ..Default::default()
                        };
                        on_event(Event::Message {
                            message: Chat::ToolCall(call.clone()),
                        });
                        Some(Message::ToolCall(call))
                    }
                    _ => None,
                };
                if blocks.len() <= index {
                    blocks.resize_with(index + 1, || None);
                }
                blocks[index] = block;
            }
            "content_block_delta" => {
                let d = &data["delta"];
                let block = blocks.get_mut(index).and_then(Option::as_mut);
                match (block, d["type"].as_str().unwrap_or_default()) {
                    (Some(Message::Agent(t)), "text_delta") => {
                        t.push_str(&str(&d["text"]));
                        on_event(Event::Message {
                            message: Chat::AgentDelta(str(&d["text"])),
                        });
                    }
                    (Some(Message::Thinking(t)), "thinking_delta") => {
                        t.text.push_str(&str(&d["thinking"]));
                        on_event(Event::Message {
                            message: Chat::ThinkingDelta(str(&d["thinking"])),
                        });
                    }
                    (Some(Message::Thinking(t)), "signature_delta") => {
                        t.encrypted
                            .get_or_insert_default()
                            .push_str(&str(&d["signature"]));
                    }
                    (Some(Message::ToolCall(c)), "input_json_delta") => {
                        let delta = str(&d["partial_json"]);
                        c.args.push_str(&delta);
                        on_event(Event::Message {
                            message: Chat::ToolCallDelta {
                                id: c.id.clone(),
                                delta,
                            },
                        });
                    }
                    _ => {}
                }
            }
            "message_delta" => {
                add_usage(&mut usage, &data["usage"]);
                stop = data["delta"]["stop_reason"].as_str().map(String::from);
            }
            "message_stop" => match stop.as_deref() {
                Some("max_tokens") => {
                    return Err(ctx.provider(&data, &data, "Response incomplete: max_tokens"));
                }
                Some("refusal") => return Err(ctx.provider(&data, &data, "Response refused")),
                _ => return Ok(turn(blocks, &usage)),
            },
            "error" => return Err(ctx.provider(&data, &data, "Provider stream error")),
            _ => {}
        }
    }
    Err(ctx.error(
        TurnErrorKind::InvalidResponse,
        "Stream ended without a message_stop",
    ))
}

fn thinking(id: String, text: String, encrypted: Option<String>) -> Message {
    Message::Thinking(Thinking {
        id,
        text,
        encrypted,
        protocol: Protocol::Anthropic,
    })
}
