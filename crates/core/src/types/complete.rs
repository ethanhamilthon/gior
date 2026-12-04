//! Completes in prompt text: `\comp\name[===[text]===]` marks a snippet from the
//! user config. Clients show it as `#name`; the model sees just `text`.

const OPEN: &str = "\\comp\\";

pub fn is_name_char(c: char) -> bool {
    c.is_alphanumeric() || c == '_' || c == '-'
}

/// Raw form of complete `name`, with a bracket level that `text` cannot close.
pub fn comp_raw(name: &str, text: &str) -> String {
    let mut eq = "===".to_string();
    while text.contains(&format!("]{eq}]")) {
        eq.push('=');
    }
    format!("{OPEN}{name}[{eq}[{text}]{eq}]")
}

/// `name[==[text]==]…` -> (name, text, length of the whole token).
fn parse(s: &str) -> Option<(&str, &str, usize)> {
    let n = s.find('[')?;
    let name = &s[..n];
    if name.is_empty() || !name.chars().all(is_name_char) {
        return None;
    }
    let eq = s[n + 1..].bytes().take_while(|&b| b == b'=').count();
    if s.as_bytes().get(n + eq + 1) != Some(&b'[') {
        return None;
    }
    let (body, close) = (n + eq + 2, format!("]{}]", "=".repeat(eq)));
    let end = body + s[body..].find(&close)?;
    Some((name, &s[body..end], end + close.len()))
}

/// Split `s` into plain text (`None`) and completes (`Some(name)`, text).
pub fn comp_split(s: &str) -> Vec<(Option<&str>, &str)> {
    let (mut out, mut start, mut from) = (vec![], 0, 0);
    while let Some(i) = s[from..].find(OPEN).map(|i| from + i) {
        from = i + OPEN.len();
        if let Some((name, text, len)) = parse(&s[from..]) {
            if i > start {
                out.push((None, &s[start..i]));
            }
            out.push((Some(name), text));
            (start, from) = (from + len, from + len);
        }
    }
    if start < s.len() {
        out.push((None, &s[start..]));
    }
    out
}

/// Text for the model: each complete replaced by its text.
pub fn comp_expand(s: &str) -> String {
    comp_split(s).into_iter().map(|(_, t)| t).collect()
}

/// Text for display: each complete replaced by `#name`.
pub fn comp_collapse(s: &str) -> String {
    let part = |(name, text): (Option<&str>, &str)| match name {
        Some(n) => format!("#{n}"),
        None => text.to_string(),
    };
    comp_split(s).into_iter().map(part).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn round_trip() {
        let s = format!(
            "a {} b {}",
            comp_raw("x", "one ]===] two"),
            comp_raw("y", "z")
        );
        assert_eq!(comp_expand(&s), "a one ]===] two b z");
        assert_eq!(comp_collapse(&s), "a #x b #y");
        let bad = "\\comp\\ \\comp\\n[=[open";
        assert_eq!(comp_expand(bad), bad);
    }
}
