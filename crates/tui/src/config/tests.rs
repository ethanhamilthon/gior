use super::{parse, prefix::Kind, theme::Color};
use serde_json::json;

#[test]
fn options_over_defaults() {
    let cfg = json!({"lines": {"output": -1, "input": 8, "code": 0.5, "picker": 6},
        "code": {"keyword": "#ff0000", "muted": "#445566"},
        "markdown": {"muted": "#789abc"},
        "ui": {"accent": "#123456", "keyword": "#ffffff"},
        "bg": {"agent": "#112233"},
        "spaces": {"agent": {"top": 1, "margin_bottom": 2}},
        "prefix": {"user": {"show": "●○", "color": "#ffffff"}, "nope": {}},
        "other_client": {"x": 1}});
    let (ui, errors) = parse(&cfg);
    assert_eq!(
        (ui.lines.output, ui.lines.input, ui.lines.code),
        (None, Some(8), None)
    );
    assert_eq!(ui.lines.picker, Some(6));
    assert_eq!(ui.code.keyword.fg, Some(Color::Rgb(255, 0, 0)));
    assert_eq!(ui.code.muted.fg, Some(Color::Rgb(68, 85, 102)));
    assert_eq!(ui.markdown.muted.fg, Some(Color::Rgb(120, 154, 188)));
    assert_eq!(ui.interface.accent.fg, Some(Color::Rgb(18, 52, 86)));
    let agent = ui.blocks.get(super::blocks::Element::Agent);
    assert_eq!(agent.bg, Some(Color::Rgb(17, 34, 51)));
    assert_eq!(
        (
            agent.top,
            agent.bottom,
            agent.margin_top,
            agent.margin_bottom
        ),
        (1, 0, 0, 2)
    );
    let user = ui.prefix.get(Kind::User);
    assert_eq!(
        (user.frame(1), user.color),
        (("○", 1), Some(Color::Rgb(255, 255, 255)))
    );
    assert_eq!(errors.len(), 3, "{errors:?}");
    assert!(
        errors[0].starts_with("client.lines.code: must be -1"),
        "{errors:?}"
    );
}

#[test]
fn reads_nested_ui_colors_and_reports_the_full_invalid_path() {
    let (ui, errors) = parse(&json!({"ui": {
        "input": {"title": "#112233", "text": 4, "complete": "#abcdef"},
        "picker": "#123456", "info": "#010203", "lines": "#040506"
    }}));
    assert_eq!(ui.input.title.fg, Some(Color::Rgb(17, 34, 51)));
    assert_eq!(ui.input.complete.fg, Some(Color::Rgb(171, 205, 239)));
    assert_eq!(ui.input.text.fg, None);
    assert_eq!(ui.interface.info.fg, Some(Color::Rgb(1, 2, 3)));
    assert_eq!(ui.interface.lines.fg, Some(Color::Rgb(4, 5, 6)));
    assert_eq!(
        errors,
        [
            "client.ui.input.text: must be a string",
            "client.ui.picker: must be a table",
        ]
    );
}
