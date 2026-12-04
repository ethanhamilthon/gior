//! Spawn notices: the core reports a finished background command to the agent as a user
//! message `<spawn id="1" cmd="..." ...>output</spawn>`; the TUI shows it as one faint
//! line with its own prefix instead.

use crate::prefix::{Kind, lead};
use crate::render::{faint, wrap};

/// The id and the command of a spawn notice.
pub(crate) fn parse(text: &str) -> Option<(String, String)> {
    if !text.starts_with("<spawn ") || !text.ends_with("</spawn>") {
        return None;
    }
    let head = &text[..text.find('\n').unwrap_or(text.len())];
    let attr = |name: &str| {
        let start = head.find(&format!(" {name}=\""))? + name.len() + 3;
        let len = head[start..].find('"')?;
        let v = &head[start..start + len];
        Some(v.replace("&quot;", "\"").replace("&amp;", "&"))
    };
    Some((attr("id")?, attr("cmd")?))
}

/// A spawn notice as printed lines: `task 1 finished, cmd`.
pub(crate) fn lines(text: &str, width: usize, frame: usize) -> Option<Vec<String>> {
    let (id, cmd) = parse(text)?;
    let line = format!("task {id} finished, {}", cmd.replace('\n', " "));
    let lead = lead(Kind::Spawn, frame);
    Some(wrap(&line, width, &lead.text, &lead.indent(), faint))
}

#[cfg(test)]
mod tests {
    #[test]
    fn parses_the_head() {
        let msg = "<spawn id=\"3\" cmd=\"echo &quot;a&quot; &amp;&amp; x > f\" worked=\"1s\" code=\"0\">\na\n</spawn>";
        let want = Some(("3".into(), "echo \"a\" && x > f".into()));
        assert_eq!(super::parse(msg), want);
        assert_eq!(super::parse("<spawn> hi"), None);
    }
}
