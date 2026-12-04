//! `/providers`: the list without API keys, adding, updating and removing.

use crate::api::Client;
use crate::types::{Event, Protocol, Request};
use crate::{state::Core, store::Store};
use serde_json::{Value, json};
use std::sync::Arc;
use tokio::sync::mpsc::unbounded_channel;

#[test]
fn providers_are_listed_added_updated_and_removed() {
    let (tx, mut rx) = unbounded_channel();
    let core = Core {
        store: Arc::new(Store::open(":memory:").unwrap()),
        client: Arc::new(Client::new(vec![])),
        inbox: Arc::default(),
        tx,
    };
    let mut run = |action: &str, value: Value| {
        assert!(
            core.dispatch(
                Request::Command {
                    id: 1.into(),
                    name: "provider".into(),
                    action: action.into(),
                    value
                },
                0,
                &mut tokio::task::JoinSet::new()
            )
            .is_none()
        );
        let Event::Result { id, outcome } = rx.try_recv().unwrap() else {
            panic!()
        };
        assert_eq!(id, 1);
        match outcome {
            crate::types::Outcome::Value { value } => Ok(value),
            crate::types::Outcome::Error { error } => Err(error),
        }
    };
    run(
        "create",
        json!({"name":"p","base_url":"http://a","api_key":"k"}),
    )
    .unwrap();
    run(
        "update",
        json!({"name":"p","base_url":"","protocol":"anthropic"}),
    )
    .unwrap();
    let p = core.store.provider("p").unwrap().unwrap();
    assert_eq!(
        (p.base_url.as_str(), p.api_key.as_str(), p.protocol),
        ("http://a", "k", Protocol::Anthropic),
        "empty and missing fields keep their values"
    );
    let list = run("list", Value::Null).unwrap();
    assert_eq!(list[0]["name"], "p");
    assert!(list[0].get("api_key").is_none());
    assert!(run("create", json!({"name":"q"})).is_err());
    run("remove", json!({"name":"p"})).unwrap();
    assert!(core.store.providers().unwrap().is_empty());
    assert!(run("remove", json!({"name":"p"})).is_err());
}
