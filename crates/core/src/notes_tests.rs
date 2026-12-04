use crate::api::Client;
use crate::types::{Event, Message, Note};
use crate::{state::Core, store::Store};
use std::sync::Arc;
use tokio::sync::mpsc::unbounded_channel;

#[test]
fn notes_are_saved_and_replayed_with_pins_replaced() {
    let _guard = crate::events::TEST_LOCK
        .lock()
        .unwrap_or_else(|e| e.into_inner());
    let (tx, mut rx) = unbounded_channel();
    let core = Core {
        store: Arc::new(Store::open(":memory:").unwrap()),
        client: Arc::new(Client::new(vec![])),
        inbox: Arc::default(),
        tx,
    };
    let mut run = core.new_run(None, "new").unwrap();
    run.session.messages.push(Message::User("hi".into()));
    let render = |text: &str, pin: Option<&str>| Note::Render {
        text: text.into(),
        prefix: Some("★".into()),
        pin: pin.map(Into::into),
    };
    for note in [
        Note::Info {
            text: "info".into(),
        },
        render("a", Some("p")),
        render("x", Some("q")),
        render("plain", None),
        render("b", Some("p")),
        render("", Some("q")),
    ] {
        super::add(note).unwrap();
    }
    run.save().unwrap();
    while rx.try_recv().is_ok() {}
    core.new_run(Some(run.session_id), "resume").unwrap();
    let mut shown = vec![];
    while let Ok(ev) = rx.try_recv() {
        match ev {
            Event::Info { text } => shown.push(text),
            Event::Render { text, pin, .. } => shown.push(format!("{text}{pin:?}")),
            _ => {}
        }
    }
    assert_eq!(shown, ["info", "plainNone", "bSome(\"p\")"]);
}
