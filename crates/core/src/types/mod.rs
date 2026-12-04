//! Shared types: the `Request`/`Event` protocol between core and clients,
//! conversation messages and tools.

mod complete;
mod error;
mod info;
mod message;
mod request;
mod tool;
mod usage;

pub use complete::*;
pub use error::{ProviderErrorDetails, TurnError, TurnErrorKind};
pub use info::*;
pub use message::*;
pub use request::Request;
pub use usage::Usage;

use serde::{Deserialize, Serialize};

/// Reasoning efforts a model can be run with.
pub const EFFORTS: [&str; 5] = ["low", "medium", "high", "xhigh", "max"];

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum Event {
    Session {
        resumed: bool,
    },
    Result {
        id: serde_json::Value,
        #[serde(flatten)]
        outcome: Outcome,
    },
    Model {
        provider: String,
        model: String,
        effort: String,
    },
    /// The client settings (`t.client`), at startup and after every change.
    /// What they mean and their defaults are up to the client.
    Client {
        config: serde_json::Value,
    },
    /// Replace the prompt draft with `text` (`t.input = ...` in the user config), with
    /// completes in raw form.
    Input {
        text: String,
    },
    /// `t.pick`: let the user pick one of `items`; `prefix` names a client prefix.
    /// Answered with `Request::Pick` (the item's key).
    Pick {
        id: u64,
        title: String,
        prefix: String,
        items: Vec<PickItem>,
    },
    /// `t.ask`: ask the user for text. Answered with `Request::Ask`.
    Ask {
        id: u64,
        title: String,
        prefix: String,
    },
    /// The question `id` is not asked anymore (nobody waits for it): close it.
    Close {
        id: u64,
    },
    /// Run client command `name` (`t.command.quit()` in Lua): one the core does not have,
    /// like the TUI's `/quit`.
    ClientAction {
        name: String,
        #[serde(default)]
        args: serde_json::Value,
    },
    /// Markdown to show like an agent message, with its own prefix (`t.render`). See
    /// `Note::Render` for `pin`.
    Render {
        text: String,
        #[serde(default)]
        prefix: Option<String>,
        #[serde(default)]
        pin: Option<String>,
    },
    /// A short notice for the user (provider added, model changed).
    Info {
        text: String,
    },
    Message {
        message: Chat,
    },
    Done {
        pending: Vec<String>,
        error: Option<TurnError>,
        interrupted: bool,
    },
    Error {
        error: String,
    },
}
#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(untagged)]
pub enum Outcome {
    Error { error: String },
    Value { value: serde_json::Value },
}
impl Event {
    pub fn result(id: serde_json::Value, res: anyhow::Result<serde_json::Value>) -> Self {
        let outcome = match res {
            Ok(value) => Outcome::Value { value },
            Err(e) => Outcome::Error {
                error: e.to_string(),
            },
        };
        Self::Result { id, outcome }
    }
}
#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(tag = "type", content = "value", rename_all = "snake_case")]
pub enum Chat {
    User(String),
    AgentDelta(String),
    ThinkingDelta(String),
    ToolCall(ToolCall),
    ToolCallDelta { id: String, delta: String },
    ToolOutput { call: ToolCall, output: ToolOutput },
    Usage(Usage),
}
