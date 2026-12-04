//! Paint the current glyph and reserve the same columns for every animation frame.

use crate::Tui;
use crate::config::theme::Style;
use crate::config::{Ui, ui};
use crate::modal::Modal;
use crate::theme::paint;
#[cfg(test)]
use tuse_core::types::Chat;
use unicode_width::UnicodeWidthStr;

pub(crate) use crate::config::prefix::Kind;

/// Width of a rendered lead. Its only escapes are SGR sequences from `paint`.
pub(crate) fn lead_width(text: &str) -> usize {
    let mut parts = text.split("\x1b[");
    let first = parts.next().unwrap_or_default().width();
    first
        + parts
            .filter_map(|p| p.split_once('m'))
            .map(|(_, text)| text.width())
            .sum::<usize>()
}

#[derive(Default)]
pub(crate) struct Lead {
    pub text: String,
    pub width: usize,
}

impl Lead {
    pub fn indent(&self) -> String {
        " ".repeat(self.width)
    }

    pub fn fit(self, room: usize) -> Self {
        if self.width <= room {
            self
        } else {
            Self::default()
        }
    }
}

pub(crate) fn lead(kind: Kind, frame: usize) -> Lead {
    render(&ui(), kind, frame)
}

pub(crate) fn render(ui: &Ui, kind: Kind, frame: usize) -> Lead {
    let style = match kind {
        Kind::Tool => ui.interface.accent,
        Kind::Context => ui.interface.faint,
        Kind::Selected => ui.picker.arrow,
        _ => Style::default(),
    };
    render_styled(ui, kind, frame, style)
}

pub(crate) fn render_styled(ui: &Ui, kind: Kind, frame: usize, style: Style) -> Lead {
    let prefix = ui.prefix.get(kind);
    let (glyph, width) = prefix.frame(frame);
    let style = Style {
        fg: prefix.color.or(style.fg),
        ..style
    };
    let gap = width + 1 - glyph.width();
    let text = format!("{}{:gap$}", paint(&style, glyph), "");
    Lead {
        text,
        width: width + 1,
    }
}

impl Tui {
    fn prompt_kind(&self) -> Kind {
        if self.busy { Kind::Working } else { Kind::User }
    }

    pub(crate) fn prompt_lead(&self) -> Lead {
        lead(self.prompt_kind(), self.frame).fit(self.width.saturating_sub(1))
    }

    /// Only tick while a prefix in the live UI can animate.
    pub(crate) fn animating(&self) -> bool {
        let prefixes = ui().prefix;
        let animated = |kind| prefixes.get(kind).animated();
        let bottom = match &self.modal {
            Some(Modal::Pick(o)) => animated(o.picker.prefix) || animated(Kind::Selected),
            Some(Modal::Ask(a)) => animated(a.prefix),
            None => animated(self.prompt_kind()),
        };
        bottom
            || (!self.pending.is_empty() && animated(Kind::Tool))
            || self
                .live
                .as_ref()
                .is_some_and(|l| l.visible() && !l.started && animated(l.kind()))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tokio::sync::mpsc::unbounded_channel;
    use tuse_core::types::Event;

    #[test]
    fn frames_are_single_glyphs_and_keep_the_same_indent() {
        let mut ui = Ui::default();
        let prefix = ui.prefix.named_mut("user").unwrap();
        prefix.set("show", "e\u{301}👩‍💻").unwrap();
        prefix.set("color", "#ffffff").unwrap();
        let a = render(&ui, Kind::User, 0);
        let b = render(&ui, Kind::User, 1);
        assert_eq!((a.width, b.width), (3, 3));
        assert_eq!(lead_width(&a.text), lead_width(&b.text));
        assert_eq!(lead_width(&b.text), 3);
        assert_eq!(a.text, "\x1b[38;2;255;255;255me\u{301}\x1b[39m  ");
        assert_eq!(b.text, "\x1b[38;2;255;255;255m👩‍💻\x1b[39m ");
        assert_eq!(render(&ui, Kind::User, 2).text, a.text);
    }

    #[test]
    fn working_prefix_replaces_the_prompt_during_a_turn() {
        let (tx, _) = unbounded_channel();
        let mut tui = Tui::new(tx, 80, 24);
        assert!(!tui.animating());
        assert_eq!(tui.prompt_lead().text, "● ");
        tui.handle(Event::Message {
            message: Chat::User("hi".into()),
        });
        assert!(tui.animating());
        assert_eq!(tui.prompt_lead().text, "⠋ ");
        tui.frame += 1;
        assert_eq!(tui.prompt_lead().text, "⠙ ");
        tui.handle(Event::Done {
            pending: vec![],
            error: None,
            interrupted: false,
        });
        assert!(!tui.animating());
        assert_eq!(tui.prompt_lead().text, "● ");
    }
}
