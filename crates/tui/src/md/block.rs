//! Renders a chunk of markdown (parsed by pulldown-cmark) into terminal lines.

use crate::config::theme::Markdown;
use crate::prefix::lead_width;
use crate::render::{plain, wrap};
use crate::theme::{close, open, paint};
use pulldown_cmark::{Alignment, Event as E, Options, Parser};

/// Turns off bold/dim, italic, underline, strike and the foreground color.
pub(super) const OFF: &str = "\x1b[22;23;24;29;39m";

#[derive(Default)]
pub(super) struct W {
    pub(super) width: usize,
    pub(super) theme: Markdown,
    pub(super) lead: (String, String),
    pub(super) out: Vec<String>,
    pub(super) text: String,
    pub(super) styles: Vec<String>,
    pub(super) lists: Vec<(Option<u64>, usize)>,
    pub(super) marker: Option<String>,
    pub(super) quote: usize,
    pub(super) code: Option<String>,
    pub(super) table: Option<(Vec<Alignment>, Vec<Vec<String>>)>,
    pub(super) row: Vec<String>,
    pub(super) link: Option<(String, String)>,
}

pub fn render(src: &str, width: usize, first: &str, rest: &str) -> Vec<String> {
    let lead = (first.to_string(), rest.to_string());
    let mut w = W {
        width,
        theme: crate::config::ui().markdown,
        lead,
        ..Default::default()
    };
    let opts = Options::ENABLE_TABLES | Options::ENABLE_STRIKETHROUGH | Options::ENABLE_TASKLISTS;
    Parser::new_ext(src, opts).for_each(|ev| w.event(ev));
    w.flush();
    w.out
}

impl W {
    /// Line prefixes: message lead, quote bars, list indent and item marker.
    pub(super) fn prefixes(&mut self) -> (String, String) {
        let lead = if self.out.is_empty() {
            &self.lead.0
        } else {
            &self.lead.1
        };
        let quote = match self.quote {
            0 => String::new(),
            n => paint(&self.theme.border, &"│ ".repeat(n)),
        };
        let indent = |lists: &[(Option<u64>, usize)]| -> String {
            lists.iter().map(|l| " ".repeat(l.1)).collect()
        };
        let rest = format!("{}{quote}{}", self.lead.1, indent(&self.lists));
        let first = match self.marker.take() {
            Some(m) => format!(
                "{lead}{quote}{}{m}",
                indent(&self.lists[..self.lists.len() - 1])
            ),
            None => format!("{lead}{quote}{}", indent(&self.lists)),
        };
        (first, rest)
    }

    pub(super) fn flush(&mut self) {
        let text = std::mem::take(&mut self.text);
        if text.trim().is_empty() && self.marker.is_none() {
            return;
        }
        let (first, rest) = self.prefixes();
        let mut lines = wrap(text.trim_end(), self.width, &first, &rest, plain);
        if let Some(l) = lines.last_mut() {
            l.push_str(OFF);
        }
        self.out.extend(lines);
    }

    /// Push a style (`Some`) or pop the innermost one (`None`).
    pub(super) fn style(&mut self, on: Option<String>) {
        match on {
            Some(s) => (self.text += &s, self.styles.push(s)).0,
            None => {
                self.styles.pop();
                self.text += OFF;
                self.text.extend(self.styles.iter().map(String::as_str));
            }
        }
    }

    fn event(&mut self, ev: E) {
        match ev {
            E::Text(t) if self.code.is_some() => *self.code.as_mut().unwrap() += &t,
            E::Text(t) | E::Html(t) | E::InlineHtml(t) => {
                if let Some(link) = &mut self.link {
                    link.1 += &t;
                }
                self.text += &t;
            }
            E::Code(t) => {
                let code = &self.theme.code;
                self.text += &format!("{}{t}{}", open(code), close(code));
                self.text.extend(self.styles.iter().map(String::as_str));
            }
            E::SoftBreak | E::HardBreak => self.text.push('\n'),
            E::TaskListMarker(done) => {
                self.text += &paint(&self.theme.muted, if done { "[x] " } else { "[ ] " });
            }
            E::FootnoteReference(l) => self.text += &format!("[^{l}]"),
            E::Rule => {
                self.flush();
                let (first, _) = self.prefixes();
                let w = self.width.saturating_sub(lead_width(&first));
                let rule = paint(&self.theme.border, &"─".repeat(w.clamp(3, 80)));
                self.out.push(format!("{first}{rule}{OFF}"));
            }
            E::Start(tag) => self.start(tag),
            E::End(tag) => self.end(tag),
            _ => {}
        }
    }
}
