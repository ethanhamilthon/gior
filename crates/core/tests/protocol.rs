//! Exercise the public channels against a controlled local provider and a real store.
use serde_json::{Value, json};
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use tuse_core::{Core, CoreOptions, types::*};

async fn request(server: &TcpListener) -> (TcpStream, Value) {
    let (socket, _) = server.accept().await.unwrap();
    let mut r = BufReader::new(socket);
    let mut n = 0;
    loop {
        let mut line = String::new();
        assert_ne!(r.read_line(&mut line).await.unwrap(), 0);
        if line == "\r\n" {
            break;
        }
        if let Some(v) = line.to_lowercase().strip_prefix("content-length:") {
            n = v.trim().parse().unwrap();
        }
    }
    let mut data = vec![0; n];
    r.read_exact(&mut data).await.unwrap();
    (r.into_inner(), serde_json::from_slice(&data).unwrap())
}
async fn complete(mut socket: TcpStream, output: Value, total: i64) {
    let event = json!({"type":"response.completed","response":{"output":output,"usage":{"total_tokens":total}}});
    let body = format!("data: {event}\n\n");
    let response = format!(
        "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}",
        body.len()
    );
    socket.write_all(response.as_bytes()).await.unwrap();
}
fn cmd(id: u64, name: &str, action: &str, value: Value) -> Request {
    Request::Command {
        id: id.into(),
        name: name.into(),
        action: action.into(),
        value,
    }
}
async fn result(rx: &mut UnboundedReceiver<Event>, expected: u64) -> Value {
    loop {
        match rx.recv().await.unwrap() {
            Event::Result { id, outcome } => {
                assert_eq!(id, expected);
                if let Outcome::Value { value } = outcome {
                    return value;
                }
                panic!("{outcome:?}");
            }
            Event::Error { error } => panic!("{error}"),
            _ => {}
        }
    }
}
async fn usage_until_done(rx: &mut UnboundedReceiver<Event>) -> Vec<i64> {
    let mut values = vec![];
    loop {
        match rx.recv().await.unwrap() {
            Event::Message {
                message: Chat::Usage(u),
            } => values.push(u.total_tokens),
            Event::Done {
                error,
                interrupted,
                pending,
            } => {
                assert!(error.is_none() && !interrupted && pending.is_empty());
                return values;
            }
            _ => {}
        }
    }
}
#[tokio::test]
async fn conversation_contract() {
    tokio::time::timeout(Duration::from_secs(15), conversation())
        .await
        .unwrap();
}
async fn conversation() {
    let dir = std::env::temp_dir().join(format!("tuse-protocol-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    let db = dir.join("sessions.db");
    let config = dir.join("init.lua");
    std::fs::write(&config,r#"local t=require('tuse'); assert(client_feature()=='ok'); assert(t.mode=='review' and t.client.test=='base'); t.client.test='user'
        t.command.direct = function()
            assert(t.llm('local', 'other-model', 'low', 'standalone') == 'plain text')
        end"#).unwrap();
    let core = Core::new(CoreOptions {
        mode: "review".into(),
        db: Some(db.display().to_string()),
        config: Some(config.display().to_string()),
        load: Some(
            "function client_feature() return 'ok' end; require('tuse').client.test='base'".into(),
        ),
    })
    .unwrap();
    let (tx, requests) = unbounded_channel();
    let (events, mut rx) = unbounded_channel();
    let engine = tokio::spawn(core.serve(requests, events));
    assert!(matches!(rx.recv().await.unwrap(),Event::Client{config} if config["test"]=="user"));
    tx.send(cmd(1, "reload", "run", Value::Null)).unwrap();
    let mut settings = vec![];
    loop {
        match rx.recv().await.unwrap() {
            Event::Client { config } => settings.push(config),
            Event::Result { id, outcome } => {
                assert_eq!(id, 1);
                assert!(matches!(outcome, Outcome::Value { .. }));
                break;
            }
            _ => {}
        }
    }
    assert_eq!(settings, [json!({"test":"user"})]);
    let server = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let url = format!("http://{}", server.local_addr().unwrap());
    tx.send(cmd(
        2,
        "provider",
        "create",
        json!({"name":"local","base_url":url}),
    ))
    .unwrap();
    result(&mut rx, 2).await;
    tx.send(cmd(
        3,
        "model",
        "set",
        json!({"provider":"local","model":"fixture"}),
    ))
    .unwrap();
    result(&mut rx, 3).await;
    let prompt = |text: &str| tx.send(Request::Prompt { text: text.into() }).unwrap();
    prompt("first");
    let (first, _) = request(&server).await;
    prompt("second");
    prompt("third");
    complete(first,json!([{"type":"function_call","call_id":"call-1","name":"lua","arguments":"{\"code\":\"1\"}"}]),11).await;
    let (second, body) = request(&server).await;
    let users: Vec<_> = body["input"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|m| m["role"] == "user")
        .map(|m| m["content"].as_str().unwrap())
        .collect();
    assert_eq!(users, ["first", "second", "third"]);
    // First response must already be durable while the second request is still open.
    let conn = rusqlite::Connection::open(&db).unwrap();
    let snap: String = conn
        .query_row("SELECT data FROM snapshots", [], |row| row.get(0))
        .unwrap();
    let s: Session = serde_json::from_str(&snap).unwrap();
    assert!(
        s.messages
            .iter()
            .any(|m| matches!(m,Message::Usage(u) if u.total_tokens==11))
    );
    // Racing a prompt with the final response must feed it exactly once. It may
    // continue this turn or start the next one; both produce the same request.
    complete(second, json!([]), 22).await;
    prompt("on the boundary");
    let (third, body) = request(&server).await;
    let boundary = body["input"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|m| m["content"] == "on the boundary")
        .count();
    assert_eq!(boundary, 1);
    complete(third, json!([]), 33).await;
    let mut live = usage_until_done(&mut rx).await;
    if live.len() == 2 {
        live.extend(usage_until_done(&mut rx).await);
    }
    assert_eq!(live, [11, 22, 33]);
    tx.send(cmd(30, "direct", "run", Value::Null)).unwrap();
    let (direct, body) = request(&server).await;
    assert_eq!(body["model"], "other-model");
    assert_eq!(body["reasoning"]["effort"], "low");
    assert_eq!(
        body["input"],
        json!([{"role":"user","content":"standalone"}])
    );
    assert_eq!(body["tools"], json!([]));
    complete(
        direct,
        json!([
            {"type":"reasoning","summary":[{"text":"private"}]},
            {"type":"message","content":[{"text":"plain text"}]}
        ]),
        99,
    )
    .await;
    result(&mut rx, 30).await;
    prompt("again");
    let (_held, _) = request(&server).await;
    prompt("not yet");
    tx.send(Request::Cancel).unwrap();
    loop {
        if let Event::Done {
            interrupted,
            pending,
            ..
        } = rx.recv().await.unwrap()
        {
            assert!(interrupted);
            assert_eq!(pending, ["not yet"]);
            break;
        }
    }
    tx.send(cmd(4, "new", "run", Value::Null)).unwrap();
    result(&mut rx, 4).await;
    tx.send(cmd(5, "resume", "list", Value::Null)).unwrap();
    let list = result(&mut rx, 5).await;
    assert_eq!(list[0]["title"], "first");
    tx.send(cmd(6, "resume", "open", json!({"id":list[0]["id"]})))
        .unwrap();
    assert!(matches!(
        rx.recv().await.unwrap(),
        Event::Session { resumed: true }
    ));
    assert!(matches!(rx.recv().await.unwrap(),Event::Model{model,..} if model=="fixture"));
    assert_eq!(usage_until_done(&mut rx).await, live);
    result(&mut rx, 6).await;
    drop(tx);
    engine.await.unwrap().unwrap();
    drop(conn);
    std::fs::remove_dir_all(dir).unwrap();
}
