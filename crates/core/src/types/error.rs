//! Structured failure reported when a turn ends.

use serde::{Deserialize, Serialize};

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TurnErrorKind {
    NoModel,
    Provider,
    Transport,
    InvalidResponse,
    Storage,
    Internal,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct TurnError {
    pub kind: TurnErrorKind,
    pub message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub provider: Option<Box<ProviderErrorDetails>>,
}

impl TurnError {
    pub(crate) fn new(kind: TurnErrorKind, message: impl Into<String>) -> Self {
        Self {
            kind,
            message: message.into(),
            provider: None,
        }
    }

    pub(crate) fn storage(action: &str, error: anyhow::Error) -> Self {
        Self::new(TurnErrorKind::Storage, format!("{action}: {error:#}"))
    }
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct ProviderErrorDetails {
    pub name: String,
    pub model: String,
    /// Numeric code from the provider payload, not the HTTP status.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub code: Option<usize>,
    /// String code from the provider payload, e.g. `rate_limit_exceeded`.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub code_text: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub http_status: Option<u16>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub request_id: Option<String>,
}
