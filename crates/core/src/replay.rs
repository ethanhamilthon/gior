//! Replaying a resumed session to the client as events.

use crate::run::Run;
use crate::types::Chat;
use crate::types::{Event, Message, Session, ToolCall, ToolOutput};

pub(crate) fn with_input(mut call: ToolCall) -> ToolCall {
    call.parse_input();
    call
}

impl Session {
    /// A checkpoint may land between a tool request and its outputs. Never rerun
    /// a possibly side-effecting tool; tell the model which results were lost.
    pub(crate) fn restore(&mut self) {
        let mut pending = Vec::new();
        for message in &self.messages {
            match message {
                Message::ToolCall(c) => pending.push(c.id.clone()),
                Message::ToolOutput(o) => pending.retain(|id| id != &o.call_id),
                _ => {}
            }
        }
        self.messages.extend(pending.into_iter().map(|call_id| {
            Message::ToolOutput(ToolOutput {
                call_id,
                is_error: true,
                output: "Tool result unavailable after session interruption".into(),
                ..Default::default()
            })
        }));
    }
}
impl Run {
    /// Re-emit the conversation as events so a client can redraw a resumed session.
    pub fn replay(&self) {
        let mut calls = std::collections::HashMap::new();
        for m in &self.session.messages {
            let ev = match m {
                Message::User(text) => Event::Message {
                    message: Chat::User(text.clone()),
                },
                Message::Agent(text) => Event::Message {
                    message: Chat::AgentDelta(text.clone()),
                },
                Message::Thinking(t) => Event::Message {
                    message: Chat::ThinkingDelta(t.text.clone()),
                },
                Message::ToolCall(c) => {
                    calls.insert(c.id.clone(), c.clone());
                    continue;
                }
                Message::ToolOutput(o) => Event::Message {
                    message: Chat::ToolOutput {
                        call: with_input(calls.remove(&o.call_id).unwrap_or_default()),
                        output: o.clone(),
                    },
                },
                Message::Note(n) => n.event(),
                Message::Usage(usage) => Event::Message {
                    message: Chat::Usage(usage.clone()),
                },
                Message::System(_) => continue,
            };
            self.tx.send(ev).ok();
        }
        let (error, interrupted) = (None, false);
        self.tx
            .send(Event::Done {
                error,
                interrupted,
                pending: vec![],
            })
            .ok();
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn restore_closes_only_unanswered_tool_calls_once() {
        let call = |id: &str| {
            Message::ToolCall(ToolCall {
                id: id.into(),
                ..Default::default()
            })
        };
        let mut s = Session {
            messages: vec![
                call("one"),
                call("two"),
                Message::ToolOutput(ToolOutput {
                    call_id: "two".into(),
                    ..Default::default()
                }),
            ],
            ..Default::default()
        };
        s.restore();
        s.restore();
        assert_eq!(s.messages.len(), 4);
        assert!(
            matches!(s.messages.last(),Some(Message::ToolOutput(o)) if o.is_error && o.call_id=="one")
        );
    }
}
