//! Picker layout: a wrapped title, a single-line input and a scrolling list of matches.

use super::Picker;
use crate::config::{Ui, theme::BOLD};
use crate::prefix::{Kind, render};
use crate::theme::paint;
use textwrap::core::display_width;

fn char_width(c: char) -> usize {
    display_width(c.encode_utf8(&mut [0; 4]))
}

/// Keep the part of the text that fits on one terminal line.
fn fit(text: &str, mut cols: usize) -> &str {
    for (i, ch) in text.char_indices() {
        let w = char_width(ch);
        if w > cols {
            return &text[..i];
        }
        cols -= w;
    }
    text
}

impl Picker {
    /// Scroll the input horizontally so the cursor stays in view.
    fn input_line(&self, width: usize, frame: usize, settings: &Ui) -> (String, usize) {
        let prefix = render(settings, self.prefix, frame).fit(width.saturating_sub(1));
        let width = width.saturating_sub(prefix.width);
        let text = self.query();
        let at = text
            .char_indices()
            .nth(self.input.cursor())
            .map_or(text.len(), |(i, _)| i);
        let (head, tail) = text.split_at(at);
        let mut col = 0;
        let mut start = at;
        for (i, ch) in head.char_indices().rev() {
            let w = char_width(ch);
            if col + w >= width {
                break;
            }
            col += w;
            start = i;
        }
        let tail = fit(tail, width - col);
        let text = paint(&settings.picker.text, &format!("{}{tail}", &head[start..]));
        let line = format!("{}{text}", prefix.text);
        (line, prefix.width + col)
    }

    /// Draw the picker and return the cursor position within its lines.
    pub(crate) fn lines(
        &self,
        width: usize,
        room: usize,
        frame: usize,
    ) -> (Vec<String>, (usize, usize)) {
        self.lines_with(width, room, frame, &crate::config::ui())
    }

    pub(super) fn lines_with(
        &self,
        width: usize,
        room: usize,
        frame: usize,
        settings: &Ui,
    ) -> (Vec<String>, (usize, usize)) {
        let room = room.min(settings.lines.picker.unwrap_or(usize::MAX));
        let (block, room) = settings
            .blocks
            .get(crate::block::Element::Picker)
            .fitted(room);
        let styles = settings.picker;
        let mut out = Vec::new();
        // The title wraps, leaving rows for the input and one item.
        if room >= 3 {
            let title = format!("{}:", self.title);
            let rows = textwrap::wrap(&title, width.max(1));
            out.extend(rows.iter().take(room - 2).map(|r| paint(&styles.title, r)));
        }
        let (line, col) = self.input_line(width, frame, settings);
        let row = block.before() + out.len();
        out.push(line);
        let limit = room.saturating_sub(out.len());
        if limit == 0 {
            return (block.decorate(out, width, true, true), (row, col));
        }
        let matches = self.matches();
        let selected = render(settings, Kind::Selected, frame).fit(width);
        let indent = selected.indent();
        if matches.is_empty() {
            let hint = format!("{indent}No matches");
            out.push(paint(&styles.description, fit(&hint, width)));
        }
        let label_room = width - selected.width;
        let longest_label = matches
            .iter()
            .map(|(_, i)| display_width(&i.label))
            .max()
            .unwrap_or(0);
        let pad = (longest_label + 2).min(label_room);
        let start = self.selected.saturating_sub(limit - 1);
        for (i, (_, it)) in matches.iter().enumerate().skip(start).take(limit) {
            let label = fit(&it.label, pad);
            let gap = pad - display_width(label);
            let desc = paint(&styles.description, fit(&it.desc, label_room - pad));
            let mut style = styles.element;
            let mark = if i == self.selected {
                style.attrs |= BOLD;
                &selected.text
            } else {
                &indent
            };
            let label = paint(&style, label);
            out.push(format!("{mark}{label}{:gap$}{desc}", ""));
        }
        (block.decorate(out, width, true, true), (row, col))
    }
}
