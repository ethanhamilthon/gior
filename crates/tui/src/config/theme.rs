//! Foreground styles for `t.client.ui`, `t.client.code` and `t.client.markdown`.
//! Colors are configurable; default colors follow the terminal palette.

/// Foreground color: a 256-color palette index (0-15 follow the terminal scheme) or RGB.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Color {
    Ansi(u8),
    Rgb(u8, u8, u8),
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Style {
    pub fg: Option<Color>,
    /// Bit set of `BOLD`, `DIM`, `ITALIC`, `UNDERLINE`, `STRIKE`.
    pub attrs: u8,
}

pub const BOLD: u8 = 1;
pub const DIM: u8 = 2;
pub const ITALIC: u8 = 4;
pub const UNDERLINE: u8 = 8;
pub const STRIKE: u8 = 16;

impl Color {
    /// Parse a `#rrggbb` hex color.
    pub fn parse(hex: &str) -> Result<Color, String> {
        let bad = || format!("expected a #rrggbb color, got {hex:?}");
        let digits = hex
            .strip_prefix('#')
            .filter(|h| h.len() == 6 && h.bytes().all(|ch| ch.is_ascii_hexdigit()))
            .ok_or_else(bad)?;
        let n = u32::from_str_radix(digits, 16).map_err(|_| bad())?;
        Ok(Color::Rgb((n >> 16) as u8, (n >> 8) as u8, n as u8))
    }
}

impl Style {
    pub const fn fg(n: u8) -> Style {
        Style {
            fg: Some(Color::Ansi(n)),
            attrs: 0,
        }
    }
    pub const fn attrs(attrs: u8) -> Style {
        Style { fg: None, attrs }
    }
}

macro_rules! theme {
    ($group:ident { $($name:ident $key:literal = $default:expr, $doc:literal;)* }) => {
        #[derive(Clone, Copy, Debug, PartialEq)]
        pub struct $group {
            $(#[doc = $doc] pub $name: Style,)*
        }

        impl Default for $group {
            fn default() -> Self {
                Self::DEFAULT
            }
        }

        impl $group {
            pub const DEFAULT: Self = Self { $($name: $default,)* };
            pub const TOKENS: &[&str] = &[$($key,)*];

            /// The token called `name`, if any.
            pub fn get_mut(&mut self, name: &str) -> Option<&mut Style> {
                match name {
                    $($key => Some(&mut self.$name),)*
                    _ => None,
                }
            }
            pub fn set(&mut self, key: &str, hex: &str) -> Result<(), String> {
                let slot = self.get_mut(key).ok_or_else(|| {
                    format!("unknown token (known: {})", Self::TOKENS.join(", "))
                })?;
                slot.fg = Some(Color::parse(hex)?);
                Ok(())
            }
        }
    };
}

theme! { Interface {
    faint "faint" = Style::fg(8), "Context reports and background task notices.";
    rule "rule" = Style::fg(238), "The line around an info notice.";
    output "output" = Style::fg(240), "Tool output.";
    error "error" = Style::fg(9), "Errors and interruptions.";
    thinking "thinking" = Style::attrs(DIM | ITALIC), "Reasoning summaries.";
    accent "accent" = Style::attrs(BOLD), "Tool names and the code marker.";
    info "info" = Style::fg(8), "Informational notice text.";
    user "user" = Style::attrs(0), "User message text and its default prefix color.";
    lines "lines" = Style::fg(8), "The omitted-line count.";
}}

theme! { Input {
    title "title" = Style::attrs(BOLD), "Input dialog title.";
    text "text" = Style::attrs(0), "Prompt and input dialog text.";
    complete "complete" = Style::attrs(BOLD), "Known #name tokens.";
}}

theme! { Picker {
    title "title" = Style::attrs(BOLD), "Picker title.";
    text "text" = Style::attrs(0), "Search query.";
    element "element" = Style::attrs(0), "Item label (bold when selected).";
    arrow "arrow" = Style::attrs(0), "Selection marker.";
    description "description" = Style::fg(8), "Item descriptions and the no-matches hint.";
}}

theme! { Markdown {
    muted "muted" = Style::fg(8), "Heading and list markers, task boxes and link URLs.";
    heading "heading" = Style::attrs(BOLD), "Markdown headings (H1 is also underlined).";
    link "link" = Style { fg: Some(Color::Ansi(12)), attrs: UNDERLINE }, "Markdown links.";
    code "code" = Style::fg(14), "Inline code and code in unknown languages.";
    border "border" = Style::attrs(DIM), "Quote bars, rules and table borders.";
}}

theme! { Code {
    muted "muted" = Style::attrs(DIM), "Syntax: operators and punctuation.";
    comment "comment" = Style::fg(8), "Syntax: comments.";
    string "string" = Style::fg(10), "Syntax: strings.";
    constant "constant" = Style::fg(11), "Syntax: numbers and constants.";
    keyword "keyword" = Style::fg(13), "Syntax: keywords and storage.";
    function "function" = Style::fg(12), "Syntax: function names.";
}}
