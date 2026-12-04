//! Drawing an editor: its lead, an optional title, scrolling and masking.

use super::Editor;
use crate::config::theme::Style;
use crate::prefix::Lead;
use crate::theme::paint;

/// How an editor is drawn: the lead (prefix) of its first row, an optional wrapped title,
/// at most `max_rows` rows (and what fits in `room`), each row passed through `paint`.
pub(crate) struct View<'a> {
    pub width: usize,
    pub room: usize,
    pub lead: Lead,
    pub title: Option<String>,
    pub title_style: Style,
    pub masked: bool,
    pub max_rows: Option<usize>,
    pub paint: &'a dyn Fn(&str) -> String,
}

impl Editor {
    /// The visible lines (title, then the rows after their lead) and the cursor
    /// (row, column) within them. Scrolls to keep the cursor in view.
    pub fn lines(&mut self, v: &View) -> (Vec<String>, (usize, usize)) {
        let cols = v.width.saturating_sub(v.lead.width + 1);
        let (rows, (row, col)) = self.rows(cols, v.masked);
        // The title wraps, leaving at least one row for the text.
        let title: Vec<String> = (v.title.iter())
            .flat_map(|t| textwrap::wrap(t, v.width.max(1)))
            .take(v.room.saturating_sub(1))
            .map(|t| paint(&v.title_style, &t))
            .collect();
        let room = v.room.saturating_sub(title.len()).max(1);
        let h = rows.len().min(v.max_rows.unwrap_or(usize::MAX).min(room));
        let scroll = self.scroll.min(row).max((row + 1).saturating_sub(h));
        self.scroll = scroll.min(rows.len() - h);
        let pad = v.lead.indent();
        let shown = rows[self.scroll..self.scroll + h].iter().enumerate();
        let shown = shown.map(|(i, r)| {
            let pre = if i == 0 { &v.lead.text } else { &pad };
            format!("{pre}{}", (v.paint)(&r.text))
        });
        let cursor = (title.len() + row - self.scroll, v.lead.width + col);
        ([title, shown.collect()].concat(), cursor)
    }
}
