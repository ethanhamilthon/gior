//! Applies core `Event`s to the TUI state: streaming text, tool calls,
//! session changes, errors and turn completion.

use crate::block::{self, Element};
use crate::config;
use tuse_core::types::Chat;

use crate::render::{tool_call_lines, tool_output_lines};
use crate::{Tui, comp, notes, spawn};
use tuse_core::types::Event;

impl Tui {
    /// An info notice.
    pub(crate) fn info(&mut self, text: &str) {
        self.printed.extend(notes::info(text, self.width));
    }

    /// An error notice.
    pub(crate) fn error(&mut self, text: &str) {
        self.printed.extend(notes::error_notice(text, self.width));
    }

    pub(crate) fn handle(&mut self, ev: Event) {
        let w = self.width;
        let thinking = matches!(
            ev,
            Event::Message {
                message: Chat::ThinkingDelta(..)
            }
        );
        match ev {
            Event::Session { resumed } => {
                self.flush_live();
                self.busy = false;
                self.usage = Default::default();
                self.last_context = None;
                self.pending.clear();
                self.pins.clear();
                if resumed {
                    self.info("Session resumed");
                } else if self.started {
                    self.info("New session started");
                }
                self.started = true;
            }
            Event::Input { text } => self.set_draft(&text),
            Event::ClientAction { name, .. } => self.run_command(name),
            ev @ (Event::Pick { .. } | Event::Ask { .. } | Event::Close { .. }) => {
                self.question(ev)
            }
            Event::Client { config } => {
                self.command("commands", "list", Default::default());
                for error in config::apply(&config) {
                    self.error(&error);
                }
            }
            Event::Info { text } => self.info(&text),
            Event::Render { text, prefix, pin } => self.render(text, prefix, pin),
            Event::Message {
                message: Chat::User(text),
            } => {
                self.flush_live();
                self.busy = true; // also for prompts sent by custom commands
                if let Some(lines) = spawn::lines(&text, w, self.frame) {
                    return self
                        .printed
                        .extend(block::decorate(Element::User, lines, w));
                }
                let lines = comp::user_lines(&text, w, self.frame);
                self.printed
                    .extend(block::decorate(Element::User, lines, w));
            }
            Event::Message {
                message: Chat::AgentDelta(text),
            }
            | Event::Message {
                message: Chat::ThinkingDelta(text),
            } => {
                self.stream_text(&text, thinking);
            }
            Event::Message {
                message: Chat::ToolCall(call),
            } => {
                self.flush_live();
                match self.pending.iter_mut().find(|c| c.id == call.id) {
                    Some(c) => *c = call,
                    None => self.pending.push(call),
                }
            }
            Event::Message {
                message: Chat::ToolCallDelta { id, delta },
            } => {
                if let Some(c) = self.pending.iter_mut().find(|c| c.id == id) {
                    c.args += &delta;
                    c.input = None; // re-parsed once per frame in `draw`
                }
            }
            Event::Message {
                message: Chat::ToolOutput { call, output },
            } => {
                self.flush_live();
                self.pending.retain(|c| c.id != call.id);
                self.printed.extend(tool_call_lines(&call, w, self.frame));
                self.printed
                    .extend(tool_output_lines(&output, w, self.frame));
            }
            Event::Done {
                error,
                interrupted,
                pending,
            } => {
                self.flush_live();
                self.busy = false;
                self.pending.clear();
                for text in pending {
                    self.info(&format!("Not sent: {text}"));
                }
                if interrupted {
                    self.error("Interrupted");
                } else if let Some(e) = error {
                    self.error(&notes::turn_error(&e));
                }
            }
            Event::Error { error } => {
                self.flush_live();
                self.error(&error);
            }
            Event::Model {
                model,
                effort,
                provider,
            } => self.model = [model, effort, provider],
            Event::Message {
                message: Chat::Usage(usage),
            } => {
                self.last_context = Some(usage.total_tokens);
                self.usage.add(&usage);
            }
            Event::Result { id, outcome } => self.result(id, outcome),
        }
    }
}
