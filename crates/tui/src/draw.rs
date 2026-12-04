//! Draws the frame: flushes finished lines to scrollback, then redraws the live
//! area (streaming text, pending tool calls) and below it either the open picker
//! or ask, or the prompt editor.

use crate::block::Element;
use crate::config;
use crate::live::live_preview;
use crate::render::tool_call_lines;
use crate::widget::View;
use crate::{Tui, comp};
use crossterm::cursor::{Hide, MoveToColumn, MoveToNextLine, MoveToPreviousLine, MoveUp, Show};
use crossterm::queue;
use crossterm::style::Print;
use crossterm::terminal::{BeginSynchronizedUpdate, Clear, ClearType, EndSynchronizedUpdate};
use std::io::{Write, stdout};

impl Tui {
    /// The prompt editor's lines and cursor.
    fn prompt(&mut self, room: usize) -> (Vec<String>, (usize, usize)) {
        let lead = self.prompt_lead();
        let names: Vec<&str> = self.completes.iter().map(|c| c.name.as_str()).collect();
        let settings = config::ui();
        let (block, room) = settings.blocks.get(Element::Input).fitted(room);
        let view = View {
            width: self.width,
            room,
            lead,
            title: None,
            title_style: settings.input.title,
            masked: false,
            max_rows: settings.lines.input,
            paint: &|row: &str| {
                comp::paint(row, &names, settings.input.text, settings.input.complete)
            },
        };
        let (lines, (row, col)) = self.input.lines(&view);
        (
            block.decorate(lines, self.width, true, true),
            (row + block.before(), col),
        )
    }

    pub(crate) fn draw(&mut self) -> std::io::Result<()> {
        let w = self.width;
        let mut top = vec![];
        if let Some(l) = self.live.as_ref().filter(|l| l.visible()) {
            top.extend(live_preview(l, w, self.frame));
        }
        for c in &mut self.pending {
            if c.input.is_none() {
                c.parse_input();
            }
            top.extend(tool_call_lines(c, w, self.frame));
        }
        top.extend(self.pinned());

        let room = self.height.saturating_sub(1);
        let (bottom, (row, col)) = match self.modal.as_mut() {
            Some(m) => m.lines(w, room, self.frame),
            None => self.prompt(room),
        };
        let keep = self.height.saturating_sub(bottom.len() + 1);
        if top.len() > keep {
            top.drain(..top.len() - keep);
        }
        let n = top.len() + bottom.len();
        let row = top.len() + row;
        let lines = [top, bottom].concat();

        let mut out = stdout().lock();
        queue!(out, BeginSynchronizedUpdate, Hide)?;
        self.clear_area(&mut out)?;
        for l in self.printed.drain(..) {
            queue!(out, Print(l), Print("\r\n"))?;
        }
        queue!(out, Print(lines.join("\r\n")))?;
        if n - 1 > row {
            queue!(out, MoveUp((n - 1 - row) as u16))?;
        }
        queue!(out, MoveToColumn(col as u16), Show, EndSynchronizedUpdate)?;
        self.cursor_row = row as u16;
        self.rows = n;
        out.flush()
    }

    /// Move to the top of the live area and erase it. A plain `ESC[J` there hits the
    /// top-left corner when the area starts the screen, and terminals like tmux treat
    /// that as clearing the screen: the old frame goes to the scrollback, piling up
    /// copies. So the first row is erased alone and `ESC[J` runs from the second one.
    pub(crate) fn clear_area(&self, out: &mut impl Write) -> std::io::Result<()> {
        queue!(out, MoveToColumn(0))?;
        if self.cursor_row > 0 {
            queue!(out, MoveUp(self.cursor_row))?;
        }
        queue!(out, Clear(ClearType::CurrentLine))?;
        if self.rows > 1 {
            queue!(
                out,
                MoveToNextLine(1),
                Clear(ClearType::FromCursorDown),
                MoveToPreviousLine(1)
            )?;
        }
        Ok(())
    }
}
