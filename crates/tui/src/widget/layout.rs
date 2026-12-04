//! Visual layout of editor text: wrapping to a width and explicit newlines.

/// One visual row of the text: index of its first char and its text.
pub(crate) struct Row {
    pub(crate) start: usize,
    pub(crate) text: String,
}

/// Lay out `text` into rows of at most `width` chars, wrapping at word boundaries
/// (a word longer than the row is cut). Returns the rows and the cursor (row, column).
pub(crate) fn layout(text: &str, cursor: usize, width: usize) -> (Vec<Row>, (usize, usize)) {
    let width = width.max(1);
    let mut rows = vec![];
    let (mut start, mut cur) = (0, Vec::<char>::new());
    let mut end_row = |start: usize, cur: &[char]| {
        rows.push(Row {
            start,
            text: cur.iter().collect(),
        })
    };
    let chars: Vec<char> = text.chars().collect();
    for (i, &c) in chars.iter().enumerate() {
        if c == '\n' {
            end_row(start, &cur);
            (start, cur) = (i + 1, vec![]);
            continue;
        }
        if cur.len() == width {
            // Break after the last space, keeping it at the end of the row.
            let cut = cur.iter().rposition(|&c| c == ' ').map_or(width, |p| p + 1);
            let rest = cur.split_off(cut);
            end_row(start, &cur);
            (start, cur) = (start + cut, rest);
        }
        cur.push(c);
    }
    // A full last row gets an empty one after it to hold the cursor.
    if cur.len() == width && cursor == chars.len() {
        end_row(start, &cur);
        (start, cur) = (chars.len(), vec![]);
    }
    end_row(start, &cur);
    let r = rows.iter().rposition(|r| r.start <= cursor).unwrap_or(0);
    let col = cursor - rows[r].start;
    (rows, (r, col))
}

/// Last cursor column within row `r` that still renders on that row.
pub(super) fn row_end(rows: &[Row], r: usize) -> usize {
    let len = rows[r].text.chars().count();
    let wrapped = rows
        .get(r + 1)
        .is_some_and(|n| n.start == rows[r].start + len);
    if wrapped { len.saturating_sub(1) } else { len }
}

#[cfg(test)]
mod tests {
    use super::layout;

    #[test]
    fn wraps_and_breaks_lines() {
        let (rows, pos) = layout("abcde\nfg", 7, 3);
        let texts: Vec<_> = rows.iter().map(|r| r.text.as_str()).collect();
        assert_eq!(texts, ["abc", "de", "fg"]);
        assert_eq!(rows[2].start, 6);
        assert_eq!(pos, (2, 1));
        assert_eq!(layout("abc", 3, 3).1, (1, 0));
        assert_eq!(layout("abc", 1, 3).0.len(), 1);
    }

    #[test]
    fn wraps_at_words() {
        let (rows, pos) = layout("ab cd efgh", 4, 4);
        let texts: Vec<_> = rows.iter().map(|r| r.text.as_str()).collect();
        assert_eq!(texts, ["ab ", "cd ", "efgh"]);
        assert_eq!((rows[1].start, rows[2].start), (3, 6));
        assert_eq!(pos, (1, 1));
        assert_eq!(layout("abcdef", 6, 4).1, (1, 2));
    }
}
