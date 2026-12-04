//! Completes in the prompt: the editor holds `#name`; tokens naming a known complete
//! are painted with the completion color and sent to the core in raw form (`comp_raw`).

use crate::config::{self, theme::Style};
use crate::prefix::{Kind, render_styled};
use crate::render::{plain, wrap};
use crate::theme;
use tuse_core::types::{Complete, comp_raw, comp_split, is_name_char};

/// Replace each `#name` whose name is in `names` with `f(name)`.
fn replace(
    s: &str,
    names: &[&str],
    text: impl Fn(&str) -> String,
    f: impl Fn(&str) -> String,
) -> String {
    let (mut out, mut at) = (String::new(), 0);
    for (i, _) in s.match_indices('#') {
        let rest = &s[i + 1..];
        let n = rest.find(|c| !is_name_char(c)).unwrap_or(rest.len());
        if i >= at && names.contains(&&rest[..n]) {
            out += &text(&s[at..i]);
            out += &f(&rest[..n]);
            at = i + 1 + n;
        }
    }
    out + &text(&s[at..])
}

/// Paint the `#name` tokens of `names` in `s`.
pub(crate) fn paint(s: &str, names: &[&str], text: Style, complete: Style) -> String {
    replace(
        s,
        names,
        |s| theme::paint(&text, s),
        |n| theme::paint(&complete, &format!("#{n}")),
    )
}

/// Prompt text for the core: known `#name` tokens become raw completes.
pub(crate) fn to_raw(s: &str, completes: &[Complete]) -> String {
    let names: Vec<&str> = completes.iter().map(|c| c.name.as_str()).collect();
    let text = |n: &str| {
        completes
            .iter()
            .find(|c| c.name == n)
            .map_or("", |c| &c.text)
    };
    replace(s, &names, str::to_owned, |n| comp_raw(n, text(n)))
}

/// A user message for display: raw completes shown as `#name`, and their names.
pub(crate) fn collapse(raw: &str) -> (String, Vec<String>) {
    let (mut text, mut names) = (String::new(), vec![]);
    for (name, t) in comp_split(raw) {
        match name {
            Some(n) => {
                text += &format!("#{n}");
                names.push(n.to_string());
            }
            None => text += t,
        }
    }
    (text, names)
}

/// Render history without applying the input widget's text color.
pub(crate) fn user_lines(raw: &str, width: usize, frame: usize) -> Vec<String> {
    user_lines_with(raw, width, frame, &config::ui())
}

fn user_lines_with(raw: &str, width: usize, frame: usize, ui: &config::Ui) -> Vec<String> {
    let text_style = ui.interface.user;
    let complete = Style {
        fg: text_style.fg.or(ui.input.complete.fg),
        ..ui.input.complete
    };
    let lead = render_styled(ui, Kind::User, frame, text_style);
    let (text, names) = collapse(raw);
    let names: Vec<_> = names.iter().map(String::as_str).collect();
    // Paint only the text, not its prefix: the latter may have a color override.
    let lines = wrap(&text, width, &lead.text, &lead.indent(), plain);
    lines
        .into_iter()
        .enumerate()
        .map(|(i, line)| {
            let prefix_len = if i == 0 { lead.text.len() } else { lead.width };
            let (prefix, text) = line.split_at(prefix_len);
            format!("{prefix}{}", paint(text, &names, text_style, complete))
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn input_text_resumes_its_own_color_after_completion() {
        let s = paint("do #rel now", &["rel"], Style::fg(9), Style::fg(10));
        assert_eq!(
            s,
            "\x1b[38;5;9mdo \x1b[39m\x1b[38;5;10m#rel\x1b[39m\x1b[38;5;9m now\x1b[39m"
        );
    }

    #[test]
    fn user_color_applies_to_history_without_darkening_the_prompt_prefix() {
        let (ui, errors) = config::parse(&serde_json::json!({"ui": {
            "user": "#000000", "input": {"text": "#dddddd", "complete": "#aabbcc"},
        }}));
        assert!(errors.is_empty());
        let raw = format!("hi {}", comp_raw("rel", "release"));
        let lines = user_lines_with(&raw, 40, 0, &ui);
        assert!(lines[0].starts_with("\x1b[38;2;0;0;0m●\x1b[39m "));
        assert!(lines[0].contains("\x1b[38;2;0;0;0mhi "));
        assert!(lines[0].contains("\x1b[1;38;2;0;0;0m#rel"));
        assert_eq!(crate::prefix::render(&ui, Kind::User, 0).text, "● ");
    }

    #[test]
    fn raw_and_back() {
        let c = |n: &str, t: &str| Complete {
            name: n.into(),
            text: t.into(),
        };
        let all = [c("rel", "Release it"), c("x", "y")];
        let raw = to_raw("do #rel, #relx and #x#x", &all);
        assert_eq!(
            tuse_core::types::comp_expand(&raw),
            "do Release it, #relx and yy"
        );
        assert_eq!(collapse(&raw).0, "do #rel, #relx and #x#x");
    }
}
