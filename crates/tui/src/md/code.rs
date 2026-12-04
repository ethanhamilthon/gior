//! Code rendering: hard-wrapping of styled spans. Code blocks in markdown are
//! drawn in the `code` style with muted punctuation; tool calls use the Lua lexer.

use crate::config::theme::Style;
use crate::prefix::lead_width;
use crate::theme::paint;
use textwrap::core::display_width;

/// A run of text with an optional style.
pub type Span = (Option<Style>, String);

pub(crate) fn punctuation(ch: u8) -> bool {
    b"+-*/%^#&~|<>=(){}[];:,.".contains(&ch)
}

/// Fenced code has no lexer; distinguish punctuation from ordinary text.
pub(super) fn fence_spans(line: &str, text: Style, muted: Style) -> Vec<Span> {
    let mut out: Vec<Span> = vec![];
    for ch in line.chars() {
        let style = Some(if ch.is_ascii() && punctuation(ch as u8) {
            muted
        } else {
            text
        });
        match out.last_mut() {
            Some((last, run)) if *last == style => run.push(ch),
            _ => out.push((style, ch.to_string())),
        }
    }
    out
}

/// Hard-wrap styled spans into lines prefixed with `first` / `rest`.
pub fn spans_lines(spans: &[Span], width: usize, first: &str, rest: &str) -> Vec<String> {
    let inner = width
        .saturating_sub(lead_width(first).max(lead_width(rest)))
        .max(10);
    let mut lines = vec![String::new()];
    let mut n = 0;
    for (col, text) in spans {
        let paint = |s: &str| match col {
            Some(c) => paint(c, s),
            None => s.to_string(),
        };
        let mut chunk = String::new();
        for ch in text.replace('\t', "    ").chars() {
            let w = display_width(ch.encode_utf8(&mut [0; 4]));
            if n + w > inner && n > 0 {
                let line = lines.last_mut().unwrap();
                line.push_str(&paint(&std::mem::take(&mut chunk)));
                lines.push(String::new());
                n = 0;
            }
            chunk.push(ch);
            n += w;
        }
        lines.last_mut().unwrap().push_str(&paint(&chunk));
    }
    (lines.into_iter().enumerate())
        .map(|(i, l)| format!("{}{l}", if i == 0 { first } else { rest }))
        .collect()
}
