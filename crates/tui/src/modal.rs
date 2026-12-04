//! The widget shown below the live area instead of the prompt: a picker or an ask. The
//! widgets are pure; this is the owner's side: what a chosen item or an answer is for
//! (`Pick`, `Then`), and which typed `/` or `#` opened a picker (`trigger`).

use crate::block::Element;
use crate::config;
use crate::pickers::Pick;
use crate::prefix::{Kind, Lead, lead};
use crate::theme::paint;
use crate::widget::{Editor, Picker, View};

/// A picker and what each of its items does.
pub(crate) struct Open {
    pub picker: Picker,
    pub file_prefix: String,
    pub picks: Vec<Pick>,
    /// The `/` or `#` typed in the prompt that opened it.
    pub trigger: Option<char>,
    /// The `t.pick` question it answers.
    pub reply: Option<u64>,
}

/// What an answer is for.
pub(crate) enum Then {
    /// The answers so far to the `/providers` questions.
    Provider(crate::form::Form),
    /// The `t.ask` question it answers.
    Reply(u64),
    /// The argument of the slash command named here.
    Command(String),
}

/// A question: a titled editor, optionally masked, with its own text (the prompt keeps
/// its draft meanwhile).
pub(crate) struct Ask {
    pub editor: Editor,
    title: String,
    pub prefix: Kind,
    pub masked: bool,
    pub then: Then,
}

pub(crate) enum Modal {
    Pick(Open),
    Ask(Ask),
}

impl From<Open> for Modal {
    fn from(open: Open) -> Self {
        Modal::Pick(open)
    }
}

impl Ask {
    pub(crate) fn new(title: &str, prefix: Kind, masked: bool, then: Then) -> Self {
        let (title, editor) = (title.into(), Editor::default());
        Self {
            editor,
            title,
            prefix,
            masked,
            then,
        }
    }

    pub(crate) fn lead(&self, width: usize, frame: usize) -> Lead {
        lead(self.prefix, frame).fit(width.saturating_sub(1))
    }

    fn lines(&mut self, width: usize, room: usize, frame: usize) -> (Vec<String>, (usize, usize)) {
        let settings = config::ui();
        let (block, room) = settings.blocks.get(Element::Input).fitted(room);
        let view = View {
            width,
            room,
            lead: self.lead(width, frame),
            title: (room >= 2).then(|| self.title.clone()),
            title_style: settings.input.title,
            masked: self.masked,
            max_rows: settings.lines.input,
            paint: &|s: &str| paint(&settings.input.text, s),
        };
        let (lines, (row, col)) = self.editor.lines(&view);
        (
            block.decorate(lines, width, true, true),
            (row + block.before(), col),
        )
    }
}

impl Modal {
    /// The question (`t.pick`, `t.ask`) this modal answers, if it is one.
    pub(crate) fn reply_id(&self) -> Option<u64> {
        match self {
            Modal::Pick(o) => o.reply,
            Modal::Ask(Ask {
                then: Then::Reply(id),
                ..
            }) => Some(*id),
            Modal::Ask(_) => None,
        }
    }

    /// Draw the widget and return the cursor position within its lines.
    pub(crate) fn lines(
        &mut self,
        width: usize,
        room: usize,
        frame: usize,
    ) -> (Vec<String>, (usize, usize)) {
        match self {
            Modal::Pick(o) => o.picker.lines(width, room, frame),
            Modal::Ask(a) => a.lines(width, room, frame),
        }
    }
}
