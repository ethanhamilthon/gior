//! Send a streaming request and read its server-sent events as JSON, for every protocol.

use super::errors::ResponseContext;
use eventsource_stream::{EventStreamError, Eventsource};
use futures::{Stream, StreamExt};
use serde_json::Value;
use std::pin::Pin;

type Raw = Result<eventsource_stream::Event, EventStreamError<reqwest::Error>>;

pub(super) struct Sse(Pin<Box<dyn Stream<Item = Raw> + Send>>);

/// Send `req` with the JSON `body`; a non-2xx reply becomes a provider error.
pub(super) async fn open(
    req: reqwest::RequestBuilder,
    body: &Value,
    ctx: &mut ResponseContext<'_>,
) -> Result<Sse, crate::types::TurnError> {
    let resp = req.json(body).send().await.map_err(|e| ctx.transport(e))?;
    ctx.record(&resp);
    if !resp.status().is_success() {
        let fallback = format!("Provider returned HTTP {}", resp.status());
        let body = resp.json::<Value>().await.unwrap_or_default();
        return Err(ctx.provider(&body, &body, &fallback));
    }
    Ok(Sse(Box::pin(resp.bytes_stream().eventsource())))
}

impl Sse {
    /// The next event: its type (the `type` field, else the SSE event name) and data.
    pub async fn next(
        &mut self,
        ctx: &ResponseContext<'_>,
    ) -> Option<Result<(String, Value), crate::types::TurnError>> {
        use crate::types::TurnErrorKind::InvalidResponse;
        let ev = match self.0.next().await? {
            Ok(ev) => ev,
            Err(EventStreamError::Transport(e)) => return Some(Err(ctx.transport(e))),
            Err(_) => {
                return Some(Err(
                    ctx.error(InvalidResponse, "Invalid provider event stream")
                ));
            }
        };
        Some(match serde_json::from_str::<Value>(&ev.data) {
            Ok(data) => Ok((data["type"].as_str().unwrap_or(&ev.event).to_string(), data)),
            Err(e) => Err(ctx.error(
                InvalidResponse,
                &format!("Invalid provider event JSON: {e}"),
            )),
        })
    }
}
