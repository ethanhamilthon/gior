use super::*;
#[test]
fn busy_prompt_is_sent_once_and_done_preserves_draft() {
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    tui.busy = true;
    tui.insert("more");
    tui.submit();
    assert!(matches!(rx.try_recv(), Ok(Request::Prompt{text}) if text=="more"));
    assert_eq!(tui.input.value(), "");
    tui.insert("draft");
    tui.handle(Event::Done {
        pending: vec![],
        error: None,
        interrupted: false,
    });
    assert_eq!(tui.input.value(), "draft");
    assert!(rx.try_recv().is_err());
}
#[test]
fn context_is_identical_after_replay() {
    use tuse_core::types::{Chat, Usage};
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    let mut tui = Tui::new(tx, 80, 24);
    let mut report = |resumed| {
        tui.handle(Event::Session { resumed });
        tui.handle(Event::Model {
            provider: "p".into(),
            model: "m".into(),
            effort: "high".into(),
        });
        for n in [17, 23] {
            tui.handle(Event::Message {
                message: Chat::Usage(Usage {
                    input_tokens: n,
                    total_tokens: n,
                    ..Default::default()
                }),
            });
        }
        tui.printed.clear();
        tui.run_command("context".into());
        std::mem::take(&mut tui.printed)
    };
    let live = report(false);
    assert!(live.iter().any(|l| l.contains("40")));
    assert!(live.iter().any(|l| l.contains("23")));
    assert_eq!(live, report(true));
    assert!(rx.try_recv().is_err());
}
