//! Snapshot round trip and the resumable session list.

use crate::store::Store;
use crate::types::{Message, Protocol, Provider, Session};

#[test]
fn snapshots() {
    let path = std::env::temp_dir().join(format!("tuse-store-{}.db", std::process::id()));
    let store = Store::open(path.to_str().unwrap()).unwrap();
    let a = store.new_session("/w", "m", "low").unwrap();
    let b = store.new_session("/w", "m", "low").unwrap();
    let other = store.new_session("/elsewhere", "m", "low").unwrap();
    let mut s = Session {
        model: "m".into(),
        ..Default::default()
    };
    s.messages.push(Message::User("hello".into()));
    store.save(a, "hello", &s).unwrap();
    store.save(a, "hello again", &s).unwrap();
    store.save(other, "x", &s).unwrap();

    let list = store.sessions("/w", b).unwrap();
    assert_eq!(
        list.len(),
        1,
        "only saved sessions in this cwd, without the current one"
    );
    assert_eq!((list[0].id, list[0].title.as_str()), (a, "hello again"));
    assert!(store.sessions("/w", a).unwrap().is_empty());
    let loaded = store.load(a).unwrap();
    assert!(matches!(&loaded.messages[0], Message::User(t) if t == "hello"));
    assert!(store.load(b).is_err());
    std::fs::remove_file(path).ok();
}

#[test]
fn old_provider_table_gets_protocol_and_headers() {
    let path = std::env::temp_dir().join(format!("tuse-migrate-{}.db", std::process::id()));
    let _ = std::fs::remove_file(&path);
    let conn = rusqlite::Connection::open(&path).unwrap();
    conn.execute_batch("CREATE TABLE providers (name TEXT PRIMARY KEY, base_url TEXT NOT NULL, api_key TEXT NOT NULL);
        INSERT INTO providers VALUES ('old', 'http://x', 'k');").unwrap();
    drop(conn);
    let store = Store::open(path.to_str().unwrap()).unwrap();
    let old = store.provider("old").unwrap().unwrap();
    assert_eq!((old.protocol, old.headers.len()), (Protocol::Openai, 0));
    let headers = [("x-a".to_string(), "b".to_string())].into();
    let p = Provider {
        name: "new".into(),
        protocol: Protocol::Anthropic,
        headers,
        ..Default::default()
    };
    store.add_provider(&p).unwrap();
    let new = store.provider("new").unwrap().unwrap();
    assert_eq!(
        (new.protocol, new.headers),
        (Protocol::Anthropic, p.headers)
    );
    std::fs::remove_file(&path).ok();
}
