//! One glyph per UI prefix. A `show` string with several glyphs loops as an animation.

use crate::config::theme::Color;
use std::sync::Arc;
use unicode_segmentation::UnicodeSegmentation;
use unicode_width::UnicodeWidthStr;

#[derive(Clone, Debug, PartialEq)]
pub struct Prefix {
    default_show: &'static str,
    show: Option<Arc<str>>,
    pub color: Option<Color>,
}

impl Prefix {
    fn frames(&self) -> impl Iterator<Item = &str> {
        self.show
            .as_deref()
            .unwrap_or(self.default_show)
            .graphemes(true)
    }

    pub fn animated(&self) -> bool {
        self.frames().nth(1).is_some()
    }

    /// The current glyph and the reserved width (stable across frames).
    pub fn frame(&self, step: usize) -> (&str, usize) {
        let frames = self.frames();
        let count = frames.count();
        let glyph = self.frames().nth(step % count).unwrap();
        let width = self.frames().map(UnicodeWidthStr::width).max().unwrap();
        (glyph, width)
    }
}

macro_rules! prefixes {
    ($($kind:ident $name:literal = $show:literal;)*) => {
        #[derive(Clone, Copy, Debug, PartialEq, Eq)]
        pub enum Kind { $($kind,)* }

        impl Kind {
            /// The kind called `name` (as in `t.client.prefix.<name>`).
            pub fn named(name: &str) -> Option<Kind> {
                match name {
                    $($name => Some(Kind::$kind),)*
                    _ => None,
                }
            }
        }

        #[derive(Clone, Debug, PartialEq)]
        pub struct Prefixes([Prefix; Self::NAMES.len()]);

        impl Prefixes {
            const NAMES: &[&str] = &[$($name,)*];
            pub const DEFAULT: Self = Self([$(Prefix {
                default_show: $show,
                show: None,
                color: None,
            },)*]);
        }
    };
}

prefixes! {
    User "user" = "●";
    Working "working" = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏";
    Agent "agent" = "◆";
    Thinking "thinking" = "∴";
    Tool "tool" = ">";
    Context "context" = "※";
    Command "command" = "/";
    Complete "complete" = "#";
    File "file" = "@";
    Model "model" = "◇";
    Session "session" = "↶";
    Effort "effort" = "≋";
    Pick "pick" = "»";
    Ask "ask" = "?";
    Selected "selected" = ">";
    Spawn "spawn" = "↳";
}

impl Prefixes {
    pub fn get(&self, kind: Kind) -> &Prefix {
        &self.0[kind as usize]
    }

    fn index(name: &str) -> Result<usize, String> {
        Self::NAMES.iter().position(|&n| n == name).ok_or_else(|| {
            let known = Self::NAMES.join(", ");
            format!("unknown prefix (known: {known})")
        })
    }

    pub fn named_mut(&mut self, name: &str) -> Result<&mut Prefix, String> {
        Ok(&mut self.0[Self::index(name)?])
    }
}

impl Prefix {
    pub fn set(&mut self, key: &str, value: &str) -> Result<(), String> {
        match key {
            "show" => {
                let invalid = value.is_empty()
                    || value.chars().any(char::is_control)
                    || value.graphemes(true).any(|g| g.width() == 0);
                if invalid {
                    return Err("must contain printable glyphs".into());
                }
                self.show = Some(value.into());
            }
            "color" => self.color = Some(Color::parse(value)?),
            _ => return Err("unknown option".into()),
        }
        Ok(())
    }
}
