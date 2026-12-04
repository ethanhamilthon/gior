//! Full-width background colors and vertical padding by element.

use super::theme::Color;
use serde_json::Value;

macro_rules! elements {
    ($($kind:ident => $name:literal),+ $(,)?) => {
        #[derive(Clone, Copy)]
        pub enum Element { $($kind),+ }

        impl Element {
            const NAMES: &[&str] = &[$($name),+];

            fn index(name: &str) -> Result<usize, String> {
                Self::NAMES.iter().position(|&key| key == name).ok_or_else(|| {
                    format!("unknown element (known: {})", Self::NAMES.join(", "))
                })
            }
        }
    };
}

elements! {
    User => "user",
    Agent => "agent",
    Render => "render",
    Thinking => "thinking",
    Code => "code",
    Output => "output",
    Info => "info",
    Input => "input",
    Picker => "picker",
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Block {
    pub bg: Option<Color>,
    pub top: usize,
    pub bottom: usize,
    pub margin_top: usize,
    pub margin_bottom: usize,
}

impl Block {
    const DEFAULT: Self = Self {
        bg: None,
        top: 0,
        bottom: 0,
        margin_top: 0,
        margin_bottom: 0,
    };
}

#[derive(Clone, Debug, PartialEq)]
pub struct Blocks([Block; Element::NAMES.len()]);

impl Blocks {
    pub const DEFAULT: Self = Self([Block::DEFAULT; Element::NAMES.len()]);

    pub fn get(&self, element: Element) -> Block {
        self.0[element as usize]
    }

    pub fn set_bg(&mut self, name: &str, hex: &str) -> Result<(), String> {
        self.0[Element::index(name)?].bg = Some(Color::parse(hex)?);
        Ok(())
    }

    pub fn set_spaces(&mut self, name: &str, value: &Value) -> Result<(), String> {
        let block = &mut self.0[Element::index(name)?];
        let map = value.as_object().ok_or("must be a table")?;
        let mut spaces = Block {
            bg: block.bg,
            ..Block::DEFAULT
        };
        for (key, value) in map {
            let slot = match key.as_str() {
                "top" => &mut spaces.top,
                "bottom" => &mut spaces.bottom,
                "margin_top" => &mut spaces.margin_top,
                "margin_bottom" => &mut spaces.margin_bottom,
                _ => return Err(format!("{key}: unknown option")),
            };
            let n = value
                .as_f64()
                .filter(|n| n.fract() == 0.0 && (0.0..=65535.0).contains(n));
            *slot = n.ok_or_else(|| format!("{key}: must be an integer from 0 to 65535"))? as usize;
        }
        *block = spaces;
        Ok(())
    }
}
