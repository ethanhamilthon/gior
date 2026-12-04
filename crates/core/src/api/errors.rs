//! Map HTTP and streamed errors of every protocol without forwarding raw provider
//! bodies or headers.

use crate::types::{Provider, ProviderErrorDetails, TurnError, TurnErrorKind};
use serde_json::Value;

pub(super) struct ResponseContext<'a> {
    provider: &'a Provider,
    model: &'a str,
    http_status: Option<u16>,
    request_id: Option<String>,
}

impl<'a> ResponseContext<'a> {
    pub fn new(provider: &'a Provider, model: &'a str) -> Self {
        Self {
            provider,
            model,
            http_status: None,
            request_id: None,
        }
    }

    pub fn record(&mut self, response: &reqwest::Response) {
        self.http_status = Some(response.status().as_u16());
        self.request_id = ["x-request-id", "request-id"]
            .iter()
            .filter_map(|name| response.headers().get(*name)?.to_str().ok())
            .find(|id| !id.trim().is_empty())
            .map(|id| self.redact(id));
    }

    pub fn transport(&self, error: reqwest::Error) -> TurnError {
        self.error(
            TurnErrorKind::Transport,
            &format!("{:#}", error.without_url()),
        )
    }

    pub fn error(&self, kind: TurnErrorKind, message: &str) -> TurnError {
        TurnError {
            kind,
            message: self.redact(message),
            provider: Some(Box::new(ProviderErrorDetails {
                name: self.provider.name.clone(),
                model: self.model.into(),
                code: None,
                code_text: None,
                http_status: self.http_status,
                request_id: self.request_id.clone(),
            })),
        }
    }

    /// HTTP and SSE may wrap fields in `error` or put them at the top level.
    pub fn provider(&self, payload: &Value, envelope: &Value, fallback: &str) -> TurnError {
        let fields = [&payload["error"], payload, &envelope["error"], envelope];
        let text = |key: &str| {
            fields
                .iter()
                .filter_map(|v| v[key].as_str())
                .find(|s| !s.trim().is_empty())
        };
        // Anthropic has no `code`, only an error `type` like `overloaded_error`.
        let code = (fields.iter().map(|v| &v["code"]))
            .chain([&payload["error"]["type"], &envelope["error"]["type"]])
            .find(|v| v.is_string() || v.is_number());
        let mut error = self.error(TurnErrorKind::Provider, text("message").unwrap_or(fallback));
        if let Some(details) = &mut error.provider {
            details.code = code
                .and_then(Value::as_u64)
                .and_then(|n| usize::try_from(n).ok());
            details.code_text = code.and_then(Value::as_str).map(|s| self.redact(s));
            if details.request_id.is_none() {
                details.request_id = text("request_id").map(|id| self.redact(id));
            }
        }
        error
    }

    /// Hide the API key and the extra header values, which may hold secrets too.
    fn redact(&self, text: &str) -> String {
        let p = self.provider;
        // Short header values (flags, versions) are no secrets and would mangle the text.
        let headers = p.headers.values().filter(|v| v.len() >= 8);
        std::iter::once(&p.api_key)
            .chain(headers)
            .filter(|s| !s.is_empty())
            .fold(text.into(), |t, s| t.replace(s.as_str(), "[redacted]"))
    }
}
