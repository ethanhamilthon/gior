use super::parse;
use serde_json::{Value, json};
use tuse_core::types::Request;

fn err_code(reply: Option<Value>) -> i64 {
    reply.unwrap()["error"]["code"].as_i64().unwrap()
}

#[test]
fn maps_methods_to_requests() {
    let (req, reply) =
        parse(r#"{"jsonrpc":"2.0","id":1,"method":"prompt","params":{"text":"hi"}}"#);
    assert!(matches!(req, Some(Request::Prompt { text }) if text == "hi"));
    assert_eq!(
        reply.unwrap(),
        json!({"jsonrpc": "2.0", "id": 1, "result": null})
    );
    let (req, _) = parse(r##"{"jsonrpc":"2.0","method":"draft","params":{"text":"#a b"}}"##);
    assert!(matches!(req, Some(Request::Draft { text }) if text == "#a b"));
    let (req, _) = parse(r#"{"jsonrpc":"2.0","method":"ask","params":{"id":3,"value":"x"}}"#);
    assert!(matches!(req, Some(Request::Ask { id: 3, value: Some(v) }) if v == "x"));
    let (req, _) = parse(r#"{"jsonrpc":"2.0","method":"ask","params":{"id":4}}"#);
    assert!(matches!(req, Some(Request::Ask { id: 4, value: None })));
    let (req, reply) = parse(r#"{"jsonrpc":"2.0","method":"cancel"}"#);
    assert!(matches!(req, Some(Request::Cancel)));
    assert!(reply.is_none());
    let (req, reply) =
        parse(r#"{"id":"a","method":"command","params":{"name":"resume","action":"list"}}"#);
    assert!(matches!(req,Some(Request::Command{id,..}) if id=="a"));
    assert!(reply.is_none());
}

#[test]
fn reports_errors() {
    assert_eq!(err_code(parse("{oops").1), -32700);
    assert_eq!(err_code(parse(r#"{"id":1}"#).1), -32600);
    assert_eq!(err_code(parse(r#"{"id":1,"method":"nope"}"#).1), -32601);
    assert_eq!(err_code(parse(r#"{"id":1,"method":"prompt"}"#).1), -32602);
    assert_eq!(
        err_code(parse(r#"{"id":1,"method":"prompt","params":[1]}"#).1),
        -32602
    );
    // Notifications never get a reply, even on errors.
    assert!(parse(r#"{"method":"nope"}"#).1.is_none());
}

#[test]
fn forwards_structured_turn_errors_as_event_notifications() {
    use super::notification;
    use tuse_core::types::{Event, ProviderErrorDetails, TurnError, TurnErrorKind};

    let ev = Event::Done {
        pending: vec![],
        interrupted: false,
        error: Some(TurnError {
            kind: TurnErrorKind::Provider,
            message: "Too many requests".into(),
            provider: Some(Box::new(ProviderErrorDetails {
                name: "test".into(),
                model: "test-model".into(),
                code: Some(1234),
                code_text: None,
                http_status: Some(429),
                request_id: Some("req-1".into()),
            })),
        }),
    };
    assert_eq!(
        notification(&ev),
        json!({
            "jsonrpc": "2.0", "method": "event", "params": {
                "type": "done", "pending": [], "interrupted": false, "error": {
                    "kind": "provider", "message": "Too many requests", "provider": {
                        "name": "test", "model": "test-model", "code": 1234,
                        "http_status": 429, "request_id": "req-1"
                    }
                }
            }
        })
    );
    let cancelled = Event::Done {
        pending: vec![],
        error: None,
        interrupted: true,
    };
    assert_eq!(
        notification(&cancelled)["params"],
        json!({
            "type": "done", "pending": [], "interrupted": true, "error": null
        })
    );
}
