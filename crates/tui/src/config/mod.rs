//! The TUI's settings: its defaults, overridden by the `t.client` table the core sends
//! (`Event::Client`). `apply` rebuilds them from that table; rendering fetches a snapshot.

pub mod blocks;
pub mod prefix;
pub mod theme;

use blocks::Blocks;
use prefix::Prefixes;
use serde_json::Value;
use std::sync::RwLock;
use theme::{Code, Input, Interface, Markdown, Picker};

#[derive(Clone, Debug, PartialEq)]
pub struct Ui {
    pub lines: Lines,
    pub interface: Interface,
    pub input: Input,
    pub picker: Picker,
    pub code: Code,
    pub markdown: Markdown,
    pub blocks: Blocks,
    pub prefix: Prefixes,
}

/// Max rendered lines per block: `Some(0)` hides the block entirely, `None` is unlimited.
/// `input` is the max height of the prompt editor (`None` grows up to the terminal height).
#[derive(Clone, Debug, PartialEq)]
pub struct Lines {
    pub output: Option<usize>,
    pub code: Option<usize>,
    pub thinking: Option<usize>,
    pub input: Option<usize>,
    pub picker: Option<usize>,
}

impl Ui {
    pub const DEFAULT: Ui = Ui {
        lines: Lines {
            output: Some(5),
            code: None,
            thinking: None,
            input: None,
            picker: Some(12),
        },
        interface: Interface::DEFAULT,
        input: Input::DEFAULT,
        picker: Picker::DEFAULT,
        code: Code::DEFAULT,
        markdown: Markdown::DEFAULT,
        blocks: Blocks::DEFAULT,
        prefix: Prefixes::DEFAULT,
    };
}

impl Default for Ui {
    fn default() -> Self {
        Self::DEFAULT
    }
}

impl Lines {
    /// Set limit `key` to `n`: -1 is unlimited, else an integer >= 0 (>= 1 for `input` and `picker`).
    pub fn set(&mut self, key: &str, n: f64) -> Result<(), String> {
        let slot = match key {
            "output" => &mut self.output,
            "code" => &mut self.code,
            "thinking" => &mut self.thinking,
            "input" => &mut self.input,
            "picker" => &mut self.picker,
            _ => return Err("unknown option".into()),
        };
        // Interactive widgets always need a row for the cursor.
        let min = if matches!(key, "input" | "picker") {
            1.0
        } else {
            0.0
        };
        *slot = match n {
            -1.0 => None,
            n if n >= min && n.fract() == 0.0 => Some(n as usize),
            _ => return Err(format!("must be -1 (unlimited) or an integer >= {min}")),
        };
        Ok(())
    }
}

static UI: RwLock<Ui> = RwLock::new(Ui::DEFAULT);

/// Snapshot of the current settings.
pub fn ui() -> Ui {
    UI.read().unwrap_or_else(|e| e.into_inner()).clone()
}

fn string(v: &Value) -> Result<&str, String> {
    v.as_str().ok_or_else(|| "must be a string".into())
}

/// The settings from `client` (the `t.client` table) over the defaults. Other top-level
/// keys are left to other clients; bad values are skipped and reported.
pub fn parse(client: &Value) -> (Ui, Vec<String>) {
    let (mut ui, mut errors) = (Ui::DEFAULT, vec![]);
    let mut each = |group: &str, f: &mut dyn FnMut(&str, &Value) -> Result<(), String>| {
        let Some(v) = group.split('.').try_fold(client, |v, key| v.get(key)) else {
            return;
        };
        let Some(map) = v.as_object() else {
            return errors.push(format!("client.{group}: must be a table"));
        };
        for (k, v) in map {
            if let Err(e) = f(k, v) {
                errors.push(format!("client.{group}.{k}: {e}"));
            }
        }
    };
    each("lines", &mut |k, v| {
        let n = v.as_f64().ok_or("must be a number")?;
        ui.lines.set(k, n)
    });
    each("ui", &mut |k, v| match k {
        "input" | "picker" => Ok(()),
        _ => ui.interface.set(k, string(v)?),
    });
    each("ui.input", &mut |k, v| ui.input.set(k, string(v)?));
    each("ui.picker", &mut |k, v| ui.picker.set(k, string(v)?));
    each("code", &mut |k, v| ui.code.set(k, string(v)?));
    each("markdown", &mut |k, v| ui.markdown.set(k, string(v)?));
    each("bg", &mut |k, v| ui.blocks.set_bg(k, string(v)?));
    each("spaces", &mut |k, v| ui.blocks.set_spaces(k, v));
    each("prefix", &mut |name, v| {
        let p = ui.prefix.named_mut(name)?;
        for (k, v) in v.as_object().ok_or("must be a table")? {
            p.set(k, string(v)?).map_err(|e| format!("{k}: {e}"))?;
        }
        Ok(())
    });
    (ui, errors)
}

/// Apply `client` (see `parse`); the errors to show.
pub fn apply(client: &Value) -> Vec<String> {
    let (ui, errors) = parse(client);
    *UI.write().unwrap_or_else(|e| e.into_inner()) = ui;
    errors
}

#[cfg(test)]
mod tests;
