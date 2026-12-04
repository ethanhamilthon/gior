//! Conversation messages, tools and tool calls/outputs, and the saved `Session`.

use super::Usage;
use serde::{Deserialize, Serialize};
use serde_json::Value;

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(tag = "type", content = "content", rename_all = "snake_case")]
pub enum Message {
    System(String),
    User(String),
    Agent(String),
    Thinking(Thinking),
    ToolCall(ToolCall),
    ToolOutput(ToolOutput),
    Usage(Usage),
    /// Shown to the user, never sent to the model.
    Note(Note),
}

/// Something for the user from the Lua config: `t.info`, `t.error`, `t.render`.
#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum Note {
    Info {
        text: String,
    },
    Error {
        text: String,
    },
    /// Markdown with its own prefix. A `pin` keeps it at the bottom; the next render with the
    /// same pin replaces it, and empty text removes it.
    Render {
        text: String,
        #[serde(default)]
        prefix: Option<String>,
        #[serde(default)]
        pin: Option<String>,
    },
}

impl Note {
    /// The event that shows it.
    pub fn event(&self) -> super::Event {
        use super::Event;
        match self.clone() {
            Note::Info { text } => Event::Info { text },
            Note::Error { text } => Event::Error { error: text },
            Note::Render { text, prefix, pin } => Event::Render { text, prefix, pin },
        }
    }
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Thinking {
    pub id: String,
    pub text: String,
    /// Opaque provider data to send the block back (an encrypted reasoning or a
    /// signature); only valid for the `protocol` that made it.
    pub encrypted: Option<String>,
    #[serde(default)]
    pub protocol: super::Protocol,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Tool {
    pub name: String,
    pub description: String,
    pub parameters: Value,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct ToolCall {
    pub id: String,
    pub name: String,
    pub args: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub input: Option<Value>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct ToolOutput {
    pub call_id: String,
    pub output: String,
    pub is_error: bool,
    /// Images the tool attached for the model (data URLs), e.g. from `fs.read`.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub images: Vec<String>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Session {
    pub messages: Vec<Message>,
    /// Name of the `Provider` serving `model`.
    #[serde(default)]
    pub provider: String,
    pub model: String,
    pub effort: String,
    /// Provider prompt cache routing key, stable for the whole session.
    #[serde(default)]
    pub cache_key: String,
}
