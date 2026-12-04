//! The live (still streaming) agent or thinking message and how it is rendered.

use crate::block::{self, Element};
use crate::config;
use crate::md;
use crate::prefix::{Kind, Lead, lead};
use crate::render::{clip_head, thinking, wrap};

pub(crate) struct Live {
    pub(crate) thinking: bool,
    pub(crate) text: String,
    pub(crate) started: bool,
    pub(crate) md: md::Md,
}

impl Live {
    pub(crate) fn kind(&self) -> Kind {
        if self.thinking {
            Kind::Thinking
        } else {
            Kind::Agent
        }
    }

    pub(crate) fn visible(&self) -> bool {
        self.started || !self.text.is_empty() || self.md.pending()
    }

    fn element(&self) -> Element {
        if self.thinking {
            Element::Thinking
        } else {
            Element::Agent
        }
    }

    fn lines(&mut self, text: &str, width: usize, prefix: &Lead) -> Vec<String> {
        let indent = prefix.indent();
        let text = if self.thinking {
            tidy(text)
        } else {
            text.into()
        };
        let mut out = vec![];
        for line in text.split('\n') {
            let first = if self.started { &indent } else { &prefix.text };
            let lines = if self.thinking {
                wrap(line, width, first, &indent, thinking)
            } else {
                self.md.line(line, width, first, &indent)
            };
            self.started |= !lines.is_empty();
            out.extend(lines);
        }
        out
    }

    fn finish(&mut self, text: &str, width: usize, frame: usize) -> Vec<String> {
        let first_chunk = !self.started;
        let prefix = lead(self.kind(), frame);
        let indent = prefix.indent();
        let mut lines = match text.is_empty() {
            true => vec![],
            false => self.lines(text, width, &prefix),
        };
        let first = if self.started { &indent } else { &prefix.text };
        lines.extend(self.md.finish(width, first, &indent));
        if self.thinking {
            lines = clip_head(lines, config::ui().lines.thinking);
        }
        block::style(self.element()).decorate(lines, width, first_chunk, true)
    }
}

/// Preview the live message without committing markdown or the prefix glyph.
pub(crate) fn live_preview(l: &Live, width: usize, frame: usize) -> Vec<String> {
    let mut tmp = Live {
        thinking: l.thinking,
        text: String::new(),
        started: l.started,
        md: l.md.clone(),
    };
    tmp.finish(&l.text, width, frame)
}

impl crate::Tui {
    pub(crate) fn flush_live(&mut self) {
        if let Some(mut l) = self.live.take().filter(Live::visible) {
            let text = std::mem::take(&mut l.text);
            self.printed.extend(l.finish(&text, self.width, self.frame));
        }
    }

    pub(crate) fn stream_text(&mut self, text: &str, thinking: bool) {
        if self.live.as_ref().map(|l| l.thinking) != Some(thinking) {
            self.flush_live();
            self.live = Some(Live {
                thinking,
                text: String::new(),
                started: false,
                md: md::Md::default(),
            });
        }
        let l = self.live.as_mut().unwrap();
        l.text += text;
        // Leave thinking live so it can be clipped as a whole.
        if let Some(i) = l.text.rfind('\n').filter(|_| !thinking) {
            let done: String = l.text.drain(..=i).collect();
            let prefix = lead(l.kind(), self.frame);
            let first = !l.started;
            let lines = l.lines(&done[..i], self.width, &prefix);
            self.printed
                .extend(block::style(l.element()).decorate(lines, self.width, first, false));
        }
    }
}

/// Thinking text without leading/trailing blank lines and with runs of
/// blank lines collapsed into one.
fn tidy(text: &str) -> String {
    let mut out: Vec<&str> = vec![];
    for line in text.trim().lines().map(str::trim_end) {
        if !(line.is_empty() && out.last().is_some_and(|p| p.is_empty())) {
            out.push(line);
        }
    }
    out.join("\n")
}
