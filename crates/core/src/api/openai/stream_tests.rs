use crate::api::Client;
use crate::api::test_server::serve;
use crate::types::{Provider, Session, TurnError, TurnErrorKind};

async fn failure(status: &str, content_type: &str, headers: &str, body: &str) -> TurnError {
    let (base_url, server) = serve(status, content_type, headers, body).await;
    let p = Provider {
        name: "test-provider".into(),
        base_url,
        api_key: "test-secret".into(),
        ..Default::default()
    };
    let mut session = Session {
        model: "test-model".into(),
        ..Default::default()
    };
    let error = Client::new(vec![])
        .run(&p, &mut session, &mut |_| {})
        .await
        .unwrap_err();
    server.await.unwrap();
    error
}

#[tokio::test]
async fn http_error_keeps_provider_code_separate_from_status() {
    let error = failure(
        "429 Too Many Requests",
        "application/json",
        "x-request-id: req-1\r\n",
        r#"{"error":{"code":1234,"message":"Bad key test-secret"},"debug":"private"}"#,
    )
    .await;
    assert_eq!(error.kind, TurnErrorKind::Provider);
    assert_eq!(error.message, "Bad key [redacted]");
    let details = error.provider.unwrap();
    assert_eq!(
        (details.name.as_str(), details.model.as_str()),
        ("test-provider", "test-model")
    );
    assert_eq!(details.code, Some(1234));
    assert_eq!(details.code_text, None);
    assert_eq!(details.http_status, Some(429));
    assert_eq!(details.request_id.as_deref(), Some("req-1"));
}

#[tokio::test]
async fn sse_errors_keep_the_provider_code_even_with_http_200() {
    for (head, payload) in [
        (
            "",
            r#"{"type":"response.failed","response":{"error":{"message":"Too busy","code":"overloaded"}}}"#,
        ),
        (
            "event: error\n",
            r#"{"message":"Too busy","code":"overloaded"}"#,
        ),
    ] {
        let body = format!("{head}data: {payload}\n\n");
        let error = failure(
            "200 OK",
            "text/event-stream",
            "request-id: req-2\r\n",
            &body,
        )
        .await;
        assert_eq!(error.kind, TurnErrorKind::Provider);
        assert_eq!(error.message, "Too busy");
        let details = error.provider.unwrap();
        assert_eq!(details.code, None);
        assert_eq!(details.code_text.as_deref(), Some("overloaded"));
        assert_eq!(details.http_status, Some(200));
        assert_eq!(details.request_id.as_deref(), Some("req-2"));
    }
}

#[tokio::test]
async fn non_json_http_errors_do_not_include_the_raw_body() {
    let error = failure("502 Bad Gateway", "text/html", "", "<p>private</p>").await;
    assert_eq!(error.kind, TurnErrorKind::Provider);
    assert_eq!(error.message, "Provider returned HTTP 502 Bad Gateway");
    let details = error.provider.unwrap();
    assert_eq!(details.code, None);
    assert_eq!(details.http_status, Some(502));
}

#[tokio::test]
async fn malformed_stream_is_an_invalid_response() {
    let error = failure("200 OK", "text/event-stream", "", "data: not json\n\n").await;
    assert_eq!(error.kind, TurnErrorKind::InvalidResponse);
    assert_eq!(error.provider.unwrap().http_status, Some(200));
}

#[tokio::test]
async fn request_failure_has_provider_context_without_http_status() {
    let p = Provider {
        name: "test-provider".into(),
        base_url: "not a URL".into(),
        api_key: "test-secret".into(),
        ..Default::default()
    };
    let mut session = Session {
        model: "test-model".into(),
        ..Default::default()
    };
    let error = Client::new(vec![])
        .run(&p, &mut session, &mut |_| {})
        .await
        .unwrap_err();
    assert_eq!(error.kind, TurnErrorKind::Transport);
    let details = error.provider.unwrap();
    assert_eq!(details.name, "test-provider");
    assert_eq!(details.model, "test-model");
    assert_eq!(details.http_status, None);
}
#[tokio::test]
async fn omitted_usage_does_not_become_a_zero_record() {
    let (url, server) = serve(
        "200 OK",
        "text/event-stream",
        "",
        "data: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n\n",
    )
    .await;
    let mut s = Session::default();
    Client::new(vec![])
        .run(
            &Provider {
                base_url: url,
                ..Default::default()
            },
            &mut s,
            &mut |_| {},
        )
        .await
        .unwrap();
    server.await.unwrap();
    assert!(s.messages.is_empty());
}
