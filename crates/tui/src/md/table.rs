//! Markdown tables drawn with box characters; cells wrap when the table
//! does not fit the terminal width.

use crate::prefix::lead_width;
use crate::theme::paint;
use pulldown_cmark::Alignment;
use textwrap::core::display_width;

fn pad(text: &str, width: usize, align: Alignment) -> String {
    let extra = width.saturating_sub(display_width(text));
    let left = match align {
        Alignment::Center => extra / 2,
        Alignment::Right => extra,
        _ => 0,
    };
    format!(
        "{}{text}{}{}",
        " ".repeat(left),
        super::block::OFF,
        " ".repeat(extra - left)
    )
}

/// Draw `rows` (the first one is the header) of already styled cells.
pub fn draw(
    rows: &[Vec<String>],
    aligns: &[Alignment],
    width: usize,
    first: &str,
    rest: &str,
) -> Vec<String> {
    let n = aligns.len();
    // Natural widths, then shrink the widest columns until the table fits.
    let mut w: Vec<usize> = (0..n)
        .map(|j| {
            (rows
                .iter()
                .filter_map(|r| r.get(j))
                .map(|c| display_width(c))
                .max())
            .unwrap_or(0)
            .max(1)
        })
        .collect();
    let prefix = lead_width(first).max(lead_width(rest));
    let avail = width.saturating_sub(prefix + 3 * n + 1);
    while w.iter().sum::<usize>() > avail {
        let (j, &max) = w.iter().enumerate().max_by_key(|(_, x)| **x).unwrap();
        if max <= 3 {
            break;
        }
        w[j] -= 1;
    }

    let theme = crate::config::ui().markdown;
    let (border, head) = (theme.border, crate::theme::open(&theme.heading));
    let rule = |l: &str, m: &str, r: &str| {
        let segs: Vec<String> = w.iter().map(|&x| "─".repeat(x + 2)).collect();
        paint(&border, &format!("{l}{}{r}", segs.join(m)))
    };
    let bar = paint(&border, "│");
    let mut out = vec![rule("┌", "┬", "┐")];
    for (i, row) in rows.iter().enumerate() {
        let wrapped: Vec<Vec<String>> = (0..n)
            .map(|j| {
                let cell = row.get(j).map(String::as_str).unwrap_or("");
                textwrap::wrap(cell, w[j])
                    .into_iter()
                    .map(|s| s.into_owned())
                    .collect()
            })
            .collect();
        let height = wrapped.iter().map(Vec::len).max().unwrap_or(1).max(1);
        for k in 0..height {
            let mut line = bar.clone();
            for j in 0..n {
                let text = wrapped[j].get(k).map(String::as_str).unwrap_or("");
                let bold = if i == 0 { head.as_str() } else { "" };
                line += &format!(" {} {bar}", pad(&format!("{bold}{text}"), w[j], aligns[j]));
            }
            out.push(line);
        }
        if i == 0 && rows.len() > 1 {
            out.push(rule("├", "┼", "┤"));
        }
    }
    out.push(rule("└", "┴", "┘"));
    (out.into_iter().enumerate())
        .map(|(i, l)| format!("{}{l}", if i == 0 { first } else { rest }))
        .collect()
}
