use crate::api::{Client, test_server::serve};
use crate::types::*;
use serde_json::{Value, json};

fn provider(base_url: String) -> Provider {
    let headers = [
        ("x-api-key".into(), "override-key".into()),
        ("x-extra".into(), "1".into()),
    ];
    Provider {
        name: "claude".into(),
        base_url,
        api_key: "test-secret".into(),
        protocol: Protocol::Anthropic,
        headers: headers.into(),
    }
}

fn sse(events: &[Value]) -> String {
    let data = |e: &Value| format!("event: {}\ndata: {e}\n\n", e["type"].as_str().unwrap());
    events.iter().map(data).collect()
}

#[tokio::test]
async fn streams_blocks_into_messages_and_events() {
    let body = sse(&[
        json!({"type": "message_start", "message": {"usage": {"input_tokens": 10, "cache_read_input_tokens": 100, "cache_creation_input_tokens": 5, "output_tokens": 1}}}),
        json!({"type": "content_block_start", "index": 0, "content_block": {"type": "thinking", "thinking": ""}}),
        json!({"type": "content_block_delta", "index": 0, "delta": {"type": "thinking_delta", "thinking": "hmm"}}),
        json!({"type": "content_block_delta", "index": 0, "delta": {"type": "signature_delta", "signature": "sig"}}),
        json!({"type": "content_block_start", "index": 1, "content_block": {"type": "text", "text": ""}}),
        json!({"type": "content_block_delta", "index": 1, "delta": {"type": "text_delta", "text": "Hi"}}),
        json!({"type": "ping"}),
        json!({"type": "content_block_start", "index": 2, "content_block": {"type": "tool_use", "id": "tu1", "name": "lua", "input": {}}}),
        json!({"type": "content_block_delta", "index": 2, "delta": {"type": "input_json_delta", "partial_json": "{\"code\":"}}),
        json!({"type": "content_block_delta", "index": 2, "delta": {"type": "input_json_delta", "partial_json": "\"1\"}"}}),
        json!({"type": "message_delta", "delta": {"stop_reason": "tool_use"}, "usage": {"output_tokens": 20}}),
        json!({"type": "message_stop"}),
    ]);
    let (base_url, server) = serve("200 OK", "text/event-stream", "", &body).await;
    let mut s = Session {
        model: "claude-x".into(),
        effort: "high".into(),
        ..Default::default()
    };
    s.messages.push(Message::User("hello".into()));
    let mut events = vec![];
    Client::new(vec![])
        .run(&provider(base_url), &mut s, &mut |e| events.push(e))
        .await
        .unwrap();
    let got = server.await.unwrap();
    assert!(got.headers.contains(&"x-api-key: override-key".into()));
    assert!(
        got.headers
            .contains(&"anthropic-version: 2023-06-01".into())
    );
    assert!(got.headers.contains(&"x-extra: 1".into()));
    assert!(got.headers.iter().any(|h| h.starts_with("post /messages ")));
    let req: Value = serde_json::from_str(&got.body).unwrap();
    assert_eq!(req["thinking"]["type"], "adaptive");
    assert_eq!(req["output_config"]["effort"], "high");

    let m = serde_json::to_value(&s.messages[1..]).unwrap();
    assert_eq!(m[0]["content"]["text"], "hmm");
    assert_eq!(m[0]["content"]["encrypted"], "sig");
    assert_eq!(m[0]["content"]["protocol"], "anthropic");
    assert_eq!(m[1]["content"], "Hi");
    assert_eq!(m[2]["content"]["args"], "{\"code\":\"1\"}");
    let usage = &m[3]["content"];
    assert_eq!(
        (
            usage["input_tokens"].as_i64(),
            usage["cached_tokens"].as_i64()
        ),
        (Some(115), Some(100))
    );
    assert_eq!(
        (
            usage["output_tokens"].as_i64(),
            usage["total_tokens"].as_i64()
        ),
        (Some(20), Some(135))
    );
    let kinds: Vec<_> = events
        .iter()
        .map(|e| serde_json::to_value(e).unwrap()["message"]["type"].clone())
        .collect();
    assert_eq!(
        kinds,
        [
            "thinking_delta",
            "agent_delta",
            "tool_call",
            "tool_call_delta",
            "tool_call_delta"
        ]
    );
}

#[tokio::test]
async fn stream_errors_keep_the_error_type() {
    let body = sse(&[
        json!({"type": "error", "error": {"type": "overloaded_error", "message": "Overloaded"}}),
    ]);
    let (base_url, server) = serve(
        "200 OK",
        "text/event-stream",
        "request-id: req-9\r\n",
        &body,
    )
    .await;
    let mut s = Session {
        model: "claude-x".into(),
        ..Default::default()
    };
    let error = Client::new(vec![])
        .run(&provider(base_url), &mut s, &mut |_| {})
        .await
        .unwrap_err();
    server.await.unwrap();
    assert_eq!(
        (error.kind, error.message.as_str()),
        (TurnErrorKind::Provider, "Overloaded")
    );
    let details = error.provider.unwrap();
    assert_eq!(details.code_text.as_deref(), Some("overloaded_error"));
    assert_eq!(details.request_id.as_deref(), Some("req-9"));
}

#[tokio::test]
async fn max_tokens_is_an_incomplete_response() {
    let body = sse(&[
        json!({"type": "message_delta", "delta": {"stop_reason": "max_tokens"}, "usage": {"output_tokens": 1}}),
        json!({"type": "message_stop"}),
    ]);
    let (base_url, server) = serve("200 OK", "text/event-stream", "", &body).await;
    let mut s = Session {
        model: "claude-x".into(),
        ..Default::default()
    };
    let error = Client::new(vec![])
        .run(&provider(base_url), &mut s, &mut |_| {})
        .await
        .unwrap_err();
    server.await.unwrap();
    assert_eq!(error.message, "Response incomplete: max_tokens");
}
