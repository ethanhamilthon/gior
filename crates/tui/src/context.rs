//! The `/context` report: token usage and active model settings.

use crate::prefix::{Kind, lead};
use crate::render::faint;
use textwrap::core::display_width;
use tuse_core::types::Usage;

/// Align keys to the left and values to the right, with at least one space between.
fn align_sides(rows: &[(&str, &str)]) -> Vec<String> {
    let width = rows
        .iter()
        .map(|(key, value)| display_width(key) + display_width(value) + 1)
        .max()
        .unwrap_or_default();
    rows.iter()
        .map(|(key, value)| {
            let gap = width - display_width(key) - display_width(value);
            format!("{key}{:gap$}{value}", "")
        })
        .collect()
}

pub(crate) fn context_lines(
    s: &Usage,
    context: Option<i64>,
    model: &str,
    effort: &str,
    provider: &str,
    frame: usize,
) -> Vec<String> {
    let marker = lead(Kind::Context, frame);
    let indent = marker.indent();
    let cached = if s.input_tokens > 0 {
        s.cached_tokens * 100 / s.input_tokens
    } else {
        0
    };
    let [model, effort, provider] =
        [model, effort, provider].map(|s| if s.is_empty() { "—" } else { s });
    let reported = |n| context.map_or_else(|| "—".into(), |_| short(n));
    align_sides(&[
        ("context", &reported(context.unwrap_or_default())),
        ("in", &reported(s.input_tokens)),
        ("out", &reported(s.output_tokens)),
        (
            "cached",
            &context.map_or_else(|| "—".into(), |_| format!("{cached}%")),
        ),
        ("model", model),
        ("effort", effort),
        ("provider", provider),
    ])
    .into_iter()
    .enumerate()
    .map(|(i, row)| {
        let prefix = if i == 0 { &marker.text } else { &indent };
        format!("{prefix}{}", faint(&row))
    })
    .collect()
}

/// 950 -> "950", 1234 -> "1.2K", 1000 -> "1K", 2500000 -> "2.5M".
fn short(n: i64) -> String {
    let (v, unit) = match n.abs() {
        a if a >= 1_000_000 => (n as f64 / 1e6, "M"),
        a if a >= 1_000 => (n as f64 / 1e3, "K"),
        _ => return n.to_string(),
    };
    let s = format!("{v:.1}");
    format!("{}{unit}", s.strip_suffix(".0").unwrap_or(&s))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn aligns_to_the_widest_pair() {
        let rows = [("provider", "cpa"), ("in", "221.8K"), ("model", "模型")];
        assert_eq!(
            align_sides(&rows),
            ["provider cpa", "in    221.8K", "model   模型"]
        );
        assert_eq!(
            align_sides(&[("provider", "cpa"), ("model", "gpt-6.2-sol")]),
            ["provider      cpa", "model gpt-6.2-sol"]
        );
    }
}
