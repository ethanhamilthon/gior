//! `docs(topic)`: how the agent itself works (its helpers, the user config, hooks...),
//! from `core/docs/*.md` built into the binary. `docs()` lists the topics.

use super::err;

/// The topics: name and text. The first line of each text is its `# Title`.
const TOPICS: &[(&str, &str)] = &[
    ("vm", include_str!("../../docs/vm.md")),
    ("config", include_str!("../../docs/config.md")),
    ("session", include_str!("../../docs/session.md")),
    ("commands", include_str!("../../docs/commands.md")),
    ("dialogs", include_str!("../../docs/dialogs.md")),
    ("hooks", include_str!("../../docs/hooks.md")),
    ("define", include_str!("../../docs/define.md")),
];

fn list() -> String {
    let title = |t: &str| {
        t.lines()
            .next()
            .unwrap_or_default()
            .trim_start_matches("# ")
            .to_string()
    };
    let lines = TOPICS.iter().map(|(n, t)| format!("- {n}: {}", title(t)));
    format!(
        "Topics (call docs(topic)):\n{}",
        lines.collect::<Vec<_>>().join("\n")
    )
}

pub(super) fn docs(_: &mlua::Lua, topic: Option<String>) -> mlua::Result<String> {
    let Some(topic) = topic else {
        return Ok(list());
    };
    match TOPICS.iter().find(|(n, _)| *n == topic) {
        Some((_, text)) => Ok(text.to_string()),
        None => Err(err(format!("docs: unknown topic {topic:?}\n{}", list()))),
    }
}
