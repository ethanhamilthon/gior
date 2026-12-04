//! Tests for the Lua highlighter.

use super::Hl;
use crate::config::theme::Code;

/// Each span as `text:token`, with tokens named by their default theme style.
fn spans(lines: &[&str]) -> Vec<String> {
    let t = Code::DEFAULT;
    let names = [
        (t.muted, "muted"),
        (t.comment, "comment"),
        (t.string, "string"),
        (t.constant, "constant"),
        (t.keyword, "keyword"),
        (t.function, "function"),
    ];
    let mut hl = Hl::new();
    hl.theme = t;
    let name = |s| {
        names
            .iter()
            .find(|(n, _)| Some(*n) == s)
            .map_or("-", |n| n.1)
    };
    (lines.iter())
        .flat_map(|l| hl.line(l))
        .map(|(s, text)| format!("{text}:{}", name(s)))
        .collect()
}

#[test]
fn tokens() {
    assert_eq!(
        spans(&[r#"local x = fs.read("a\"b") -- note"#]),
        [
            "local:keyword",
            " x :-",
            "=:muted",
            " fs:-",
            ".:muted",
            "read:function",
            "(:muted",
            r#""a\"b":string"#,
            "):muted",
            " :-",
            "-- note:comment"
        ]
    );
    assert_eq!(
        spans(&["n = 0x1F + 1.5e-3 + .5 or nil"]),
        [
            "n :-",
            "=:muted",
            " :-",
            "0x1F:constant",
            " :-",
            "+:muted",
            " :-",
            "1.5e-3:constant",
            " :-",
            "+:muted",
            " :-",
            ".5:constant",
            " :-",
            "or:keyword",
            " :-",
            "nil:constant"
        ]
    );
    assert_eq!(
        spans(&["print 'hi'; t:m{1}"]),
        [
            "print:function",
            " :-",
            "'hi':string",
            ";:muted",
            " t:-",
            "::muted",
            "m:function",
            "{:muted",
            "1:constant",
            "}:muted"
        ]
    );
}

#[test]
fn long_brackets_span_lines() {
    assert_eq!(
        spans(&["x = [==[a", "]]b", "c]==] .. y --[[ c1", "c2 ]] end"]),
        [
            "x :-",
            "=:muted",
            " :-",
            "[==[a:string",
            "]]b:string",
            "c]==]:string",
            " :-",
            "..:muted",
            " y :-",
            "--[[ c1:comment",
            "c2 ]]:comment",
            " :-",
            "end:keyword"
        ]
    );
}

#[test]
fn partial_input() {
    // Streaming code can stop anywhere: unclosed strings, brackets and numbers.
    for cut in [
        r#"s = "abc"#,
        r#"s = "a\"#,
        "x = [[",
        "x = [=",
        "-- [",
        "n = 1e",
        "é = 'ü",
    ] {
        let joined: String = spans(&[cut])
            .iter()
            .map(|s| s.rsplit_once(':').unwrap().0)
            .collect();
        assert_eq!(joined, cut);
    }
}
