//! Tests for the markdown renderer.

fn render(src: &str, width: usize) -> Vec<String> {
    // Like the live message: use "* " until the first chunk is rendered.
    let (mut md, mut out) = (super::Md::default(), vec![]);
    for l in src.split('\n') {
        let lead = if out.is_empty() { "* " } else { "  " };
        out.extend(md.line(l, width, lead, "  "));
    }
    let lead = if out.is_empty() { "* " } else { "  " };
    out.extend(md.finish(width, lead, "  "));
    out
}

fn plain(src: &str, width: usize) -> Vec<String> {
    let mut out = String::new();
    let mut esc = false;
    for c in render(src, width).join("\n").chars() {
        match c {
            '\x1b' => esc = true,
            'm' if esc => esc = false,
            _ if !esc => out.push(c),
            _ => {}
        }
    }
    out.split('\n').map(|l| l.trim_end().to_string()).collect()
}

#[test]
fn smoke() {
    let src = "# Heading\nText with **bold**, *italic*, `code` and [a link](http://x.y).\n- item\n  - nested\n1. first\n> quote\n\n---\n```rust\nfn main() {}\n```\nsnake_case and 2 * 3 * 4";
    for o in render(src, 40) {
        println!("{o}");
    }
}

#[test]
fn blocks() {
    let src = "# Title\nsome *text*\nnext line\n\n\n- a\n  - b\n2. two\n3. three\n\n> quoted\n```\nlet x = 1;\n\nlet y = 2;\n```";
    let out = plain(src, 40);
    println!("{}", out.join("\n"));
    let want = [
        "* # Title",
        "  some text",
        "  next line",
        "",
        "  - a",
        "    - b",
        "  2. two",
        "  3. three",
        "",
        "  │ quoted",
        "  let x = 1;",
        "",
        "  let y = 2;",
    ];
    assert_eq!(out, want);
}

#[test]
fn table() {
    let src = "Intro\n\n| Name | Count |  Note |\n|:-----|------:|:----:|\n| `core` | 861 | **big** |\n| api | 151 | a\\|b |\n\nAfter";
    let out = plain(src, 60);
    println!("{}", out.join("\n"));
    assert_eq!(out[0], "* Intro");
    assert_eq!(out[2], "  ┌──────┬───────┬──────┐");
    assert_eq!(out[3], "  │ Name │ Count │ Note │");
    assert_eq!(out[5], "  │ core │   861 │ big  │");
    assert_eq!(out[6], "  │ api  │   151 │ a|b  │");
    assert_eq!(out.last().unwrap(), "  After");
    for l in render(src, 24) {
        assert!(textwrap::core::display_width(&l) <= 24, "{l}");
    }
}

#[test]
fn code() {
    let src = "```lua\nlocal x = fs.read(\"a\") -- note\nprint([[long\nstring]], 42, nil)\n```";
    let out = render(src, 60);
    println!("{}", out.join("\n"));
    assert_eq!(
        plain(src, 60),
        [
            "* local x = fs.read(\"a\") -- note",
            "  print([[long",
            "  string]], 42, nil)"
        ]
    );
    // Fences use the Markdown code color and mute punctuation without a lexer.
    assert!(
        out[0].contains("\x1b[38;5;14mlocal x ") && out[0].contains("\x1b[2m=\x1b[22m"),
        "{:?}",
        out[0]
    );
    // An open fence while streaming still renders as code.
    assert_eq!(plain("```\nfn a()", 40), ["* fn a()"]);
}

#[test]
fn buffered_markdown_uses_the_prefix_at_render_time() {
    let mut md = super::Md::default();
    assert!(md.line("Hello", 80, "● ", "  ").is_empty());
    assert!(md.clone().finish(80, "○ ", "  ")[0].starts_with("○ Hello"));
    assert!(md.line("", 80, "◆ ", "  ")[0].starts_with("◆ Hello"));
}

#[test]
fn keeps_heading_levels_and_list_markers() {
    assert_eq!(
        plain("## Second\n### Third\n\n* item\n\n7. numbered", 40),
        [
            "* ## Second",
            "  ### Third",
            "",
            "  - item",
            "",
            "  7. numbered"
        ]
    );
}
