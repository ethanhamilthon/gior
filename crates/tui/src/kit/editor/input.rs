use super::{AtomKind, Editor};
use std::path::Path;

impl Editor {
    pub fn input(&self) -> String {
        let mut out = String::new();
        for &c in &self.buf {
            if let Some(atom) = self.atom(c) {
                let (name, path) = match &atom.kind {
                    AtomKind::File(p) => ("file", p),
                    AtomKind::Image { path, .. } => ("image", path),
                };
                out.push('\\');
                out.push_str(name);
                out.push('{');
                for c in path.to_string_lossy().chars() {
                    if matches!(c, '\\' | '}') {
                        out.push('\\');
                    }
                    out.push(c);
                }
                out.push('}');
            } else {
                if c == '\\' {
                    out.push('\\');
                }
                out.push(c);
            }
        }
        out
    }

    pub fn from_input(mut input: &str) -> Self {
        let mut editor = Self::default();
        while !input.is_empty() {
            if let Some(s) = input.strip_prefix("\\\\") {
                editor.insert("\\");
                input = s;
                continue;
            }
            if let Some((image, path, rest)) = token(input) {
                editor.insert_attachment(Path::new(&path), image);
                input = rest;
                continue;
            }
            // Copy plain runs; malformed escapes are literal text.
            let first = input.chars().next().unwrap().len_utf8();
            let end = input[first..].find('\\').map_or(input.len(), |n| n + first);
            editor.insert(&input[..end]);
            input = &input[end..];
        }
        editor
    }

    pub fn insert_attachment(&mut self, path: &Path, image: bool) {
        if image {
            self.insert_image(path.to_path_buf());
        } else {
            let name: String = path
                .to_string_lossy()
                .chars()
                .map(|c| if c.is_control() { '�' } else { c })
                .collect();
            self.insert_atom(&format!("@{name}"), AtomKind::File(path.to_path_buf()));
        }
    }
}

fn token(input: &str) -> Option<(bool, String, &str)> {
    let (image, tail) = if let Some(tail) = input.strip_prefix("\\file{") {
        (false, tail)
    } else {
        (true, input.strip_prefix("\\image{")?)
    };
    let mut path = String::new();
    let mut chars = tail.char_indices();
    while let Some((n, c)) = chars.next() {
        match c {
            '}' => return (!path.is_empty()).then_some((image, path, &tail[n + 1..])),
            '\\' => match chars.next()? {
                (_, c @ ('}' | '\\')) => path.push(c),
                _ => return None,
            },
            '\0' => return None,
            c => path.push(c),
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn escapes_round_trip_without_turning_literal_text_into_attachments() {
        let mut original = Editor::default();
        original.insert(r"é @typed \file{literal} ");
        original.insert_attachment(Path::new(r"path with spaces\x}.txt"), false);
        original.insert("\n");
        original.insert_attachment(Path::new("case.png"), true);
        let input = original.input();
        assert_eq!(
            input,
            "é @typed \\\\file{literal} \\file{path with spaces\\\\x\\}.txt}\n\\image{case.png}"
        );
        let mut recovered = Editor::from_input(&input);
        assert_eq!(recovered.input(), input);
        assert_eq!(
            recovered.refs().files,
            [Path::new(r"path with spaces\x}.txt")]
        );
        assert_eq!(recovered.refs().images.len(), 1);
        recovered.backspace();
        assert!(recovered.refs().images.is_empty());
        assert_eq!(
            Editor::from_input(r"\file{unfinished").text(),
            r"\file{unfinished"
        );
    }
}
