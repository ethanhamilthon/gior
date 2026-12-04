//! What a client asks the core to do.

use serde::{Deserialize, Serialize};

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum Request {
    Prompt {
        text: String,
    },
    Cancel,
    Command {
        id: serde_json::Value,
        name: String,
        action: String,
        #[serde(default)]
        value: serde_json::Value,
    },
    Pick {
        id: u64,
        value: Option<String>,
    },
    Ask {
        id: u64,
        value: Option<String>,
    },
    /// The prompt draft in the client changed to `text` (what `t.input` reads). Like
    /// prompts it holds completes in raw form.
    Draft {
        text: String,
    },
}
