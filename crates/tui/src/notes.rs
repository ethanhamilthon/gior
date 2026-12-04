//! Notes in the history: notices (`── text ──` across the width, for info and errors) and
//! `t.render` markdown with its own prefix, which a `pin` keeps at the bottom instead.

use crate::block::{self, Element};
use crate::md::Md;
use crate::prefix::{Kind, Lead, lead};
use crate::render::{Paint, error};
use crate::theme::{interface, paint};
use tuse_core::types::TurnError;
use unicode_width::UnicodeWidthStr;

fn rule(s: &str) -> String {
    paint(&interface().rule, s)
}

/// `── text ───…` across `width`; a text that does not fit wraps under the first row.
fn notice(text: &str, width: usize, text_style: Paint, rule_style: Paint) -> Vec<String> {
    let rows: Vec<String> = text
        .lines()
        .flat_map(|l| textwrap::wrap(l, width.saturating_sub(8).max(10)))
        .map(|r| r.into_owned())
        .collect();
    let line = |n: usize| rule_style(&"─".repeat(n));
    match &rows[..] {
        [] => vec![line(width)],
        [row] => {
            let left = width.saturating_sub(row.width() + 2) / 2;
            let right = width.saturating_sub(left + row.width() + 2);
            vec![format!(
                "{} {} {}",
                line(left),
                text_style(row),
                line(right)
            )]
        }
        [first, rest @ ..] => {
            let right = width.saturating_sub(first.width() + 5);
            let mut out = vec![format!("{} {} {}", line(3), text_style(first), line(right))];
            out.extend(rest.iter().map(|r| format!("    {}", text_style(r))));
            out
        }
    }
}

pub(crate) fn info(text: &str, width: usize) -> Vec<String> {
    let info = |s: &str| paint(&interface().info, s);
    block::decorate(Element::Info, notice(text, width, info, rule), width)
}

pub(crate) fn error_notice(text: &str, width: usize) -> Vec<String> {
    block::decorate(Element::Info, notice(text, width, error, error), width)
}

pub(crate) fn turn_error(error: &TurnError) -> String {
    let mut parts = Vec::new();
    let provider = error.provider.as_ref();
    if let Some(status) = provider.and_then(|p| p.http_status) {
        parts.push(status.to_string());
    }
    parts.push(error.message.clone());
    if let Some(p) = provider {
        if let Some(code) = p.code {
            parts.push(format!("code {code}"));
        } else if let Some(code) = &p.code_text {
            parts.push(format!("code {code}"));
        }
    }
    let mut text = parts.join(" · ");
    text.retain(|c| !c.is_control() || c.is_whitespace());
    text.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// The lead of a `t.render` prefix: a prefix name (`agent`), else the glyphs themselves.
fn render_lead(prefix: Option<&str>, frame: usize) -> Lead {
    let glyph = match prefix {
        None => return lead(Kind::Agent, frame),
        Some(p) => match Kind::named(p) {
            Some(kind) => return lead(kind, frame),
            None => p,
        },
    };
    Lead {
        text: format!("{glyph} "),
        width: glyph.width() + 1,
    }
}

/// `text` as markdown lines after the prefix's lead.
pub(crate) fn markdown(
    text: &str,
    prefix: Option<&str>,
    width: usize,
    frame: usize,
) -> Vec<String> {
    let (lead, mut md, mut out) = (render_lead(prefix, frame), Md::default(), vec![]);
    let indent = lead.indent();
    for line in text.split('\n') {
        let first = if out.is_empty() { &lead.text } else { &indent };
        out.extend(md.line(line, width, first, &indent));
    }
    let first = if out.is_empty() { &lead.text } else { &indent };
    out.extend(md.finish(width, first, &indent));
    block::decorate(Element::Render, out, width)
}

/// A pinned render: its pin, text and prefix.
pub(crate) type Pin = (String, String, Option<String>);

impl crate::Tui {
    /// `t.render`: print it, or put it among the pinned ones (empty text unpins).
    pub(crate) fn render(&mut self, text: String, prefix: Option<String>, pin: Option<String>) {
        let Some(pin) = pin else {
            let lines = markdown(&text, prefix.as_deref(), self.width, self.frame);
            return self.printed.extend(lines);
        };
        match self.pins.iter().position(|p| p.0 == pin) {
            Some(i) if text.is_empty() => _ = self.pins.remove(i),
            Some(i) => self.pins[i] = (pin, text, prefix),
            None if text.is_empty() => {}
            None => self.pins.push((pin, text, prefix)),
        }
    }

    /// The pinned renders' lines, drawn above the prompt.
    pub(crate) fn pinned(&self) -> Vec<String> {
        let each = self
            .pins
            .iter()
            .map(|(_, t, p)| markdown(t, p.as_deref(), self.width, self.frame));
        each.flatten().collect()
    }
}

#[cfg(test)]
#[path = "notes_tests.rs"]
mod tests;
