//! Model API clients behind one entry point: `Client::run` streams one model reply and
//! appends its messages to the session. The provider's `protocol` picks the wire format
//! (`openai`: Responses API, `anthropic`: Messages API); each lives in its own module and
//! only shares this thin layer: requests with auth and extra headers, SSE reading, errors.

mod anthropic;
mod errors;
mod models;
mod openai;
mod sse;
#[cfg(test)]
mod test_server;

use crate::types::{Event, Message, Protocol, Provider, Session, Tool, TurnError, Usage};
use reqwest::header::{HeaderMap, HeaderName, HeaderValue};

pub struct Client {
    pub tools: Vec<Tool>,
    http: reqwest::Client,
}

/// What one model reply produced, in order.
pub(crate) struct Turn {
    pub messages: Vec<Message>,
    pub usage: Option<Usage>,
}

impl Client {
    pub fn new(tools: Vec<Tool>) -> Self {
        let http = reqwest::Client::new();
        Self { tools, http }
    }

    pub async fn run(
        &self,
        p: &Provider,
        s: &mut Session,
        on_event: &mut (dyn FnMut(Event) + Send),
    ) -> Result<(), TurnError> {
        let turn = match p.protocol {
            Protocol::Openai => openai::run(self, p, s, on_event).await?,
            Protocol::Anthropic => anthropic::run(self, p, s, on_event).await?,
        };
        s.messages.extend(turn.messages);
        if let Some(u) = turn.usage {
            s.messages.push(Message::Usage(u));
        }
        Ok(())
    }

    /// A request to `{base_url}/{path}` with the protocol's auth, then the provider's
    /// extra headers (they replace auth headers of the same name).
    fn request(
        &self,
        p: &Provider,
        method: reqwest::Method,
        path: &str,
    ) -> reqwest::RequestBuilder {
        let url = format!("{}/{path}", p.base_url.trim_end_matches('/'));
        let req = self.http.request(method, url);
        let req = match p.protocol {
            Protocol::Openai => req.bearer_auth(&p.api_key),
            Protocol::Anthropic => req
                .header("x-api-key", &p.api_key)
                .header("anthropic-version", "2023-06-01"),
        };
        let extra: HeaderMap = (p.headers.iter())
            .filter_map(|(k, v)| {
                let name = HeaderName::from_bytes(k.as_bytes()).ok()?;
                Some((name, HeaderValue::from_str(v).ok()?))
            })
            .collect();
        req.headers(extra)
    }
}
