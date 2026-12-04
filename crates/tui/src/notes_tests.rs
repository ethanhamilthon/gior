use super::notice;

#[test]
fn notices_span_the_width() {
    let plain = |s: &str| s.to_string();
    assert_eq!(notice("hi", 12, plain, plain), ["──── hi ────"]);
    let long = notice("aaaa bbbb cccc", 18, plain, plain);
    assert_eq!(long, ["─── aaaa bbbb ────", "    cccc"]);
}

#[test]
fn pins_stay_at_the_bottom_until_cleared() {
    let (tx, _rx) = tokio::sync::mpsc::unbounded_channel();
    let mut tui = crate::Tui::new(tx, 40, 10);
    let pin = || Some("p".to_string());
    tui.render("one".into(), Some("★".into()), pin());
    tui.render("two".into(), Some("★".into()), pin());
    assert!(tui.pinned().len() == 1 && tui.pinned()[0].starts_with("★ two"));
    tui.render("".into(), None, pin());
    assert!(tui.pinned().is_empty() && tui.printed.is_empty());
    tui.render("plain".into(), None, None);
    assert_eq!(tui.printed.len(), 1);
}

#[test]
fn turn_failure_prints_a_compact_notice() {
    use tuse_core::types::{Event, ProviderErrorDetails, TurnError, TurnErrorKind};

    let (tx, _rx) = tokio::sync::mpsc::unbounded_channel();
    let mut tui = crate::Tui::new(tx, 120, 10);
    tui.handle(Event::Done {
        pending: vec![],
        interrupted: false,
        error: Some(TurnError {
            kind: TurnErrorKind::Provider,
            message: "Too many requests".into(),
            provider: Some(Box::new(ProviderErrorDetails {
                name: "test-provider".into(),
                model: "test-model".into(),
                code: Some(1234),
                code_text: None,
                http_status: Some(429),
                request_id: Some("req-1".into()),
            })),
        }),
    });
    assert_eq!(tui.printed.len(), 1);
    let text = &tui.printed[0];
    assert!(
        text.contains("429 · Too many requests · code 1234"),
        "{text:?}"
    );
    assert!(!text.contains("req-1") && !text.contains("test-provider"));
}
