//! Plain data the core lists for clients: commands, sessions, completes, models, providers.

use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Command {
    pub name: String,
    pub desc: String,
    /// The name of its argument, if it takes one: a client asks for it when none is given.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub arg: Option<String>,
}

/// A saved session that can be resumed.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct SessionInfo {
    pub id: i64,
    pub updated_at: String,
    pub title: String,
}

/// A named text snippet from the user config (`t.complete.name = text`).
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct Complete {
    pub name: String,
    pub text: String,
}

/// One choice of a `t.pick` picker: `key` is what the Lua code gets back.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct PickItem {
    pub key: String,
    pub label: String,
    #[serde(default)]
    pub desc: String,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct ModelInfo {
    pub provider: String,
    pub id: String,
}

/// The wire protocol a provider speaks; the `api` module picks the client by it.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Protocol {
    /// OpenAI Responses API.
    #[default]
    Openai,
    /// Anthropic Messages API.
    Anthropic,
}

impl Protocol {
    pub fn as_str(self) -> &'static str {
        match self {
            Protocol::Openai => "openai",
            Protocol::Anthropic => "anthropic",
        }
    }

    pub fn parse(s: &str) -> Option<Self> {
        [Protocol::Openai, Protocol::Anthropic]
            .into_iter()
            .find(|p| p.as_str() == s)
    }
}

/// An API endpoint added with `/providers` or `t.provider`.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Provider {
    pub name: String,
    pub base_url: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub api_key: String,
    #[serde(default)]
    pub protocol: Protocol,
    /// Extra HTTP headers sent with every request, after the auth ones (so they can
    /// override them). Set from the config (`t.provider.name = {headers = ...}`).
    #[serde(default)]
    pub headers: BTreeMap<String, String>,
}
