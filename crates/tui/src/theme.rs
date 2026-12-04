//! Turns theme `Style`s into ANSI escape sequences.

use crate::config;
use crate::config::theme::{BOLD, Color, DIM, ITALIC, Interface, STRIKE, Style, UNDERLINE};

const CODES: [(u8, &str, &str); 5] = [
    (BOLD, "1", "22"),
    (DIM, "2", "22"),
    (ITALIC, "3", "23"),
    (UNDERLINE, "4", "24"),
    (STRIKE, "9", "29"),
];

/// Current UI foreground styles.
pub(crate) fn interface() -> Interface {
    config::ui().interface
}

fn sgr(codes: Vec<String>) -> String {
    match codes.is_empty() {
        true => String::new(),
        false => format!("\x1b[{}m", codes.join(";")),
    }
}

/// Escape sequence that turns `s` on.
pub(crate) fn open(s: &Style) -> String {
    let mut codes: Vec<String> = (CODES.iter())
        .filter(|(a, ..)| s.attrs & a != 0)
        .map(|(_, on, _)| on.to_string())
        .collect();
    match s.fg {
        Some(Color::Ansi(n)) => codes.push(format!("38;5;{n}")),
        Some(Color::Rgb(r, g, b)) => codes.push(format!("38;2;{r};{g};{b}")),
        None => {}
    }
    sgr(codes)
}

/// Escape sequence that turns `s` off (leaving unrelated attributes alone).
pub(crate) fn close(s: &Style) -> String {
    let mut codes: Vec<String> = vec![];
    for (a, _, off) in CODES {
        if s.attrs & a != 0 && !codes.iter().any(|c| c == off) {
            codes.push(off.into());
        }
    }
    if s.fg.is_some() {
        codes.push("39".into());
    }
    sgr(codes)
}

pub(crate) fn paint(s: &Style, text: &str) -> String {
    match text.is_empty() {
        true => String::new(),
        false => format!("{}{text}{}", open(s), close(s)),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn paints_styles() {
        let s = Style {
            fg: Some(Color::parse("#ff8000").unwrap()),
            attrs: BOLD | DIM,
        };
        assert_eq!(paint(&s, "x"), "\x1b[1;2;38;2;255;128;0mx\x1b[22;39m");
        assert_eq!(paint(&Style::fg(13), "x"), "\x1b[38;5;13mx\x1b[39m");
        assert_eq!(paint(&Style::default(), "x"), "x");
        assert!(Color::parse("red").is_err() && Color::parse("#12345g").is_err());
    }
}
