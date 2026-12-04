//! Lua syntax highlighting: a small line-by-line lexer. It carries open long
//! comments/strings (`--[[ ]]`, `[==[ ]==]`) across lines, so code that is still
//! streaming in highlights correctly, cut anywhere.

use crate::config;
use crate::config::theme::{Code, Style};
use crate::md::{Span, punctuation};

const KEYWORDS: &[&str] = &[
    "and", "break", "do", "else", "elseif", "end", "for", "function", "goto", "if", "in", "local",
    "not", "or", "repeat", "return", "then", "until", "while",
];

pub struct Hl {
    theme: Code,
    /// Open long bracket from a previous line: (is a comment, level).
    open: Option<(bool, usize)>,
}

/// Level of a long bracket `[==[` at the start of `s`.
fn long_open(s: &str) -> Option<usize> {
    let level = s
        .strip_prefix('[')?
        .bytes()
        .take_while(|&b| b == b'=')
        .count();
    (s.as_bytes().get(level + 1) == Some(&b'[')).then_some(level)
}

/// End (exclusive) of the closing `]==]` of `level` in `line`, searching from `from`.
fn long_close(line: &str, from: usize, level: usize) -> Option<usize> {
    let close = format!("]{}]", "=".repeat(level));
    line[from..].find(&close).map(|i| from + i + close.len())
}

impl Hl {
    pub fn new() -> Self {
        Hl {
            theme: config::ui().code,
            open: None,
        }
    }

    /// Length of the token at `i` ending with the long bracket at `line[start..]`
    /// (`start` is after `--` for a comment); an unclosed one stays open.
    fn long(&mut self, line: &str, i: usize, start: usize, level: usize, comment: bool) -> usize {
        let body = start + level + 2;
        long_close(line, body, level).unwrap_or_else(|| {
            self.open = Some((comment, level));
            line.len()
        }) - i
    }

    pub fn line(&mut self, line: &str) -> Vec<Span> {
        let (t, b, mut out) = (self.theme, line.as_bytes(), vec![]);
        let mut i = 0;
        if let Some((comment, level)) = self.open {
            let end = long_close(line, 0, level);
            self.open = self.open.filter(|_| end.is_none());
            i = end.unwrap_or(line.len());
            let style = if comment { t.comment } else { t.string };
            push(&mut out, Some(style), &line[..i]);
        }
        while i < b.len() {
            let rest = &line[i..];
            let (len, style) = match b[i] {
                b'-' if rest.starts_with("--") => match long_open(&rest[2..]) {
                    Some(level) => (self.long(line, i, i + 2, level, true), Some(t.comment)),
                    None => (rest.len(), Some(t.comment)),
                },
                b'[' if long_open(rest).is_some() => {
                    let level = long_open(rest).unwrap_or(0);
                    (self.long(line, i, i, level, false), Some(t.string))
                }
                q @ (b'"' | b'\'') => {
                    let mut j = i + 1;
                    while j < b.len() && b[j] != q {
                        j += if b[j] == b'\\' { 2 } else { 1 };
                    }
                    ((j + 1).min(b.len()) - i, Some(t.string))
                }
                c if c.is_ascii_digit()
                    || (c == b'.' && b.get(i + 1).is_some_and(u8::is_ascii_digit)) =>
                {
                    (number(b, i) - i, Some(t.constant))
                }
                c if c.is_ascii_alphabetic() || c == b'_' => {
                    let n = (rest.bytes())
                        .take_while(|c| c.is_ascii_alphanumeric() || *c == b'_')
                        .count();
                    let word = &rest[..n];
                    let next = rest[n..].trim_start();
                    let style = match word {
                        "true" | "false" | "nil" => Some(t.constant),
                        w if KEYWORDS.contains(&w) => Some(t.keyword),
                        _ if next.starts_with(['(', '"', '\'', '{'])
                            || long_open(next).is_some() =>
                        {
                            Some(t.function)
                        }
                        _ => None,
                    };
                    (n, style)
                }
                c if punctuation(c) => (1, Some(t.muted)),
                _ => (rest.chars().next().map_or(1, char::len_utf8), None),
            };
            push(&mut out, style, &line[i..i + len]);
            i += len;
        }
        out
    }
}

/// End of the number starting at `i`: digits, letters (hex, exponents), dots
/// and a sign right after an exponent marker.
fn number(b: &[u8], i: usize) -> usize {
    let hex = b[i..].starts_with(b"0x") || b[i..].starts_with(b"0X");
    let mut j = i;
    while j < b.len() {
        let (c, prev) = (b[j], if j > i { b[j - 1] } else { 0 });
        let exp = match hex {
            true => matches!(prev, b'p' | b'P'),
            false => matches!(prev, b'e' | b'E'),
        };
        if !(c.is_ascii_alphanumeric() || c == b'.' || (exp && matches!(c, b'+' | b'-'))) {
            break;
        }
        j += 1;
    }
    j
}

/// Append text, merging it into the last span when the style is the same.
pub(crate) fn push(out: &mut Vec<Span>, style: Option<Style>, text: &str) {
    match out.last_mut() {
        Some((s, t)) if *s == style => t.push_str(text),
        _ if text.is_empty() => {}
        _ => out.push((style, text.into())),
    }
}

#[cfg(test)]
#[path = "lua_tests.rs"]
mod tests;
