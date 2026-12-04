//! Rendering helpers for the TUI: text styles, word wrapping, line clipping
//! ("… +N lines") and formatting of tool calls and tool outputs.

use crate::block::{self, Element};
use crate::config;
use crate::lua::Hl;
use crate::md::spans_lines;
use crate::prefix::{Kind, lead, lead_width};
use crate::theme::{interface, paint};
use tuse_core::types::{ToolCall, ToolOutput};

/// Styles a piece of text.
pub(crate) type Paint = fn(&str) -> String;
pub(crate) fn plain(s: &str) -> String {
    s.into()
}
pub(crate) fn faint(s: &str) -> String {
    paint(&interface().faint, s)
}
pub(crate) fn output(s: &str) -> String {
    paint(&interface().output, s)
}
pub(crate) fn thinking(s: &str) -> String {
    paint(&interface().thinking, s)
}
pub(crate) fn accent(s: &str) -> String {
    paint(&interface().accent, s)
}
pub(crate) fn error(s: &str) -> String {
    paint(&interface().error, s)
}

pub(crate) fn wrap(text: &str, width: usize, first: &str, rest: &str, style: Paint) -> Vec<String> {
    let inner = width
        .saturating_sub(lead_width(first).max(lead_width(rest)))
        .max(10);
    textwrap::wrap(&text.replace('\t', "    "), inner)
        .iter()
        .enumerate()
        .map(|(i, l)| format!("{}{}", if i == 0 { first } else { rest }, style(l)))
        .collect()
}

pub(crate) fn more(n: usize) -> String {
    format!("  {}", paint(&interface().lines, &format!("… +{n} lines")))
}

/// Keep the first `n` lines (cut the end). `Some(0)` → nothing, `None` → unlimited.
pub(crate) fn clip_end(mut lines: Vec<String>, n: Option<usize>) -> Vec<String> {
    match n {
        Some(0) => vec![],
        Some(n) if lines.len() > n => {
            let cut = lines.len() - n;
            lines.truncate(n);
            lines.push(more(cut));
            lines
        }
        _ => lines,
    }
}

/// Keep the last `n` lines (cut the head). `Some(0)` → nothing, `None` → unlimited.
pub(crate) fn clip_head(mut lines: Vec<String>, n: Option<usize>) -> Vec<String> {
    match n {
        Some(0) => vec![],
        Some(n) if lines.len() > n => {
            let cut = lines.len() - n;
            lines.drain(..cut);
            lines.insert(0, more(cut));
            lines
        }
        _ => lines,
    }
}

pub(crate) fn tool_call_lines(call: &ToolCall, width: usize, frame: usize) -> Vec<String> {
    block::decorate(Element::Code, tool_call_content(call, width, frame), width)
}

fn tool_call_content(call: &ToolCall, width: usize, frame: usize) -> Vec<String> {
    let marker = lead(Kind::Tool, frame);
    let indent = marker.indent();
    let code = call
        .input
        .as_ref()
        .and_then(|i| i["code"].as_str())
        .filter(|c| call.name == "lua" && !c.is_empty());
    let Some(code) = code else {
        // A `lua` call whose code has not streamed in yet: just the code marker.
        if call.name == "lua" {
            return vec![marker.text.trim_end().into()];
        }
        return wrap(&call.name, width, &marker.text, &indent, accent);
    };
    let mut hl = Hl::new();
    let lines = code
        .lines()
        .enumerate()
        .flat_map(|(i, l)| {
            let first = if i == 0 { &marker.text } else { &indent };
            spans_lines(&hl.line(l), width, first, &indent)
        })
        .collect();
    clip_end(lines, config::ui().lines.code)
}

pub(crate) fn tool_output_lines(out: &ToolOutput, width: usize, frame: usize) -> Vec<String> {
    let indent = lead(Kind::Tool, frame).indent();
    let style: Paint = if out.is_error { error } else { output };
    let text = match out.output.trim_end_matches('\n') {
        "" => "(no output)",
        t => t,
    };
    let lines = clip_head(
        wrap(text, width, &indent, &indent, style),
        config::ui().lines.output,
    );
    block::decorate(Element::Output, lines, width)
}
