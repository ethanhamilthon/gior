//! Streaming markdown for agent messages. Lines are buffered into chunks
//! separated by blank lines (outside code fences); each finished chunk is
//! parsed with pulldown-cmark and rendered by `block`.

mod block;
mod code;
mod table;
mod tags;
#[cfg(test)]
mod tests;

pub(crate) use code::punctuation;
pub use code::{Span, spans_lines};

#[derive(Clone, Default)]
pub struct Md {
    buf: Vec<String>,
    /// Open code fence: fence char and run length.
    fence: Option<(char, usize)>,
    /// A blank line separates the next chunk from the previous one.
    gap: bool,
}

impl Md {
    /// Feed one source line (no trailing '\n'); returns lines of finished chunks.
    pub fn line(&mut self, line: &str, width: usize, first: &str, rest: &str) -> Vec<String> {
        let t = line.trim();
        if let Some((c, n)) = fence_run(t) {
            match self.fence {
                None => self.fence = Some((c, n)),
                Some((o, m)) if o == c && n >= m && t.chars().count() == n => self.fence = None,
                _ => {}
            }
        } else if self.fence.is_none() && t.is_empty() {
            let out = self.finish(width, first, rest);
            self.gap |= !out.is_empty();
            return out;
        }
        self.buf.push(line.into());
        vec![]
    }

    /// True while a chunk is buffered (it will print on `finish`).
    pub fn pending(&self) -> bool {
        !self.buf.is_empty()
    }

    /// Render the buffered chunk; call it when the message ends.
    pub fn finish(&mut self, width: usize, first: &str, rest: &str) -> Vec<String> {
        if self.buf.is_empty() {
            return vec![];
        }
        let src = std::mem::take(&mut self.buf).join("\n");
        self.fence = None;
        let mut out = match std::mem::take(&mut self.gap) {
            true => vec![rest.trim_end().to_string()],
            false => vec![],
        };
        out.extend(block::render(&src, width, first, rest));
        out
    }
}

/// A code fence marker (``` or ~~~, 3+ chars) at the start of a trimmed line.
fn fence_run(t: &str) -> Option<(char, usize)> {
    let c = t.chars().next().filter(|c| *c == '`' || *c == '~')?;
    let n = t.chars().take_while(|&x| x == c).count();
    (n >= 3).then_some((c, n))
}
