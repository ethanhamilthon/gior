//! Decorate rendered blocks without moving their content or prefixes horizontally.

use crate::config::theme::Color;
use crate::config::{self, blocks::Block};
use textwrap::core::display_width;

pub(crate) use crate::config::blocks::Element;

pub(crate) fn style(element: Element) -> Block {
    config::ui().blocks.get(element)
}

pub(crate) fn decorate(element: Element, lines: Vec<String>, width: usize) -> Vec<String> {
    style(element).decorate(lines, width, true, true)
}

impl Block {
    /// Leave at least one row for the cursor when padding a widget.
    pub(crate) fn fitted(mut self, room: usize) -> (Self, usize) {
        let mut spare = room.saturating_sub(1);
        for space in [
            &mut self.top,
            &mut self.bottom,
            &mut self.margin_top,
            &mut self.margin_bottom,
        ] {
            *space = (*space).min(spare);
            spare -= *space;
        }
        (self, spare + 1)
    }

    pub(crate) fn before(self) -> usize {
        self.top + self.margin_top
    }

    /// Streaming callers can apply top and bottom padding separately.
    pub(crate) fn decorate(
        self,
        mut lines: Vec<String>,
        width: usize,
        first: bool,
        last: bool,
    ) -> Vec<String> {
        let before = first && !lines.is_empty();
        let after = last && (!lines.is_empty() || !first);
        if before && self.top != 0 {
            lines.splice(..0, (0..self.top).map(|_| String::new()));
        }
        if after && self.bottom != 0 {
            lines.resize_with(lines.len() + self.bottom, String::new);
        }
        if let Some(bg) = self.bg {
            let on = match bg {
                Color::Ansi(n) => format!("\x1b[48;5;{n}m"),
                Color::Rgb(r, g, b) => format!("\x1b[48;2;{r};{g};{b}m"),
            };
            for line in &mut lines {
                // Nested code rows may have their own background or explicitly none.
                if !line.starts_with("\x1b[48;") && !line.starts_with("\x1b[49m") {
                    let tail = width.saturating_sub(display_width(line));
                    *line = format!("{on}{line}{:tail$}\x1b[49m", "");
                }
            }
        }
        if before && self.margin_top != 0 {
            lines.splice(..0, (0..self.margin_top).map(|_| "\x1b[49m".into()));
        }
        if after && self.margin_bottom != 0 {
            lines.resize_with(lines.len() + self.margin_bottom, || "\x1b[49m".into());
        }
        lines
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn background_covers_content_and_padding_without_moving_the_prefix() {
        let style = Block {
            bg: Some(Color::Rgb(1, 2, 3)),
            top: 1,
            bottom: 1,
            margin_top: 1,
            margin_bottom: 1,
        };
        let lines = style.decorate(vec!["\x1b[1m◆\x1b[22m 猫".into()], 6, true, true);
        assert_eq!(lines.len(), 5);
        assert_eq!((&lines[0][..], &lines[4][..]), ("\x1b[49m", "\x1b[49m"));
        let lines = &lines[1..4];
        assert!(lines.iter().all(|line| display_width(line) == 6));
        assert_eq!(lines[0], "\x1b[48;2;1;2;3m      \x1b[49m");
        assert!(lines[1].starts_with("\x1b[48;2;1;2;3m\x1b[1m◆"));
    }

    #[test]
    fn streaming_edges_and_nested_backgrounds_do_not_repeat() {
        let mut parent = style(Element::Agent);
        parent.bg = Some(Color::Rgb(1, 2, 3));
        parent.top = 1;
        parent.bottom = 1;
        let mut code = style(Element::Code);
        code.bg = Some(Color::Rgb(4, 5, 6));
        code.margin_top = 1;
        let nested = code.decorate(vec!["x".into()], 4, true, true);
        let first = parent.decorate(nested, 4, true, false);
        assert_eq!(first.len(), 3);
        assert_eq!(first[1], "\x1b[49m");
        assert_eq!(first[2], "\x1b[48;2;4;5;6mx   \x1b[49m");
        let next = parent.decorate(vec!["y".into()], 4, false, false);
        assert_eq!(next.len(), 1);
        let last = parent.decorate(vec![], 4, false, true);
        assert_eq!(last, ["\x1b[48;2;1;2;3m    \x1b[49m"]);
    }

    #[test]
    fn widget_padding_reserves_a_cursor_row() {
        let style = Block {
            bg: None,
            top: 2,
            bottom: 2,
            margin_top: 1,
            margin_bottom: 1,
        };
        let (style, room) = style.fitted(4);
        assert_eq!((style.top, style.bottom, room), (2, 1, 1));
    }
}
