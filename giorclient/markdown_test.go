package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
)

const sampleMD = "# Title\n\nA **strong word** and `code`.\n\n- first\n- second\n  - subitem\n\n| File | Status |\n|---|---|\n| a.go | ready now |\n\n> quoted text\n\n```go\nfunc main() {\n    println(\"hi\")\n}\n```\n\nDone 世界!"

func TestMarkdownChunks(t *testing.T) {
	want := renderMarkdown(sampleMD, 80) + "\n"
	for _, s := range []string{bold + accent + "Title", bold + "strong word", "• first", "• second", "┌", "a.go", "ready now", "│ quoted text", "func main()", "    println", "Done 世界!"} {
		if !strings.Contains(want, s) && !strings.Contains(ansi.Strip(want), s) {
			t.Errorf("missing %q in %q", s, ansi.Strip(want))
		}
	}
	for _, step := range []int{1, 2, 5, 17, len(sampleMD)} {
		m := ui{width: 80}
		var got string
		for i := 0; i < len(sampleMD); i += step {
			got += m.event(g.Event{Kind: "text.delta", Text: sampleMD[i:min(i+step, len(sampleMD))]})
		}
		got += m.event(g.Event{Kind: "turn.finished", Text: "completed"})
		if got != want || m.last != sampleMD {
			t.Fatalf("step %d: %q", step, got)
		}
	}
}
func TestMarkdownEarly(t *testing.T) {
	m := ui{width: 80}
	for _, tc := range [][2]string{{"# Head", ""}, {"\nBody", "Head\n"}, {"\n\n- item\n", "\nBody\n"}, {"- second\n\n", "\n• item\n"}, {"```txt\n", "• second\n"}, {"# raw\n", "\ntxt\n│ # raw\n"}, {"```\n", ""}, {"unfinished", ""}} {
		if got := ansi.Strip(m.reply(tc[0], false)); got != tc[1] {
			t.Fatalf("%q: got %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := m.event(g.Event{Kind: "error", Text: "oops"}); ansi.Strip(got) != "\nunfinished\n\n# error: oops\n" || m.flush() != "" {
		t.Fatal(got)
	}
}
func TestMarkdownWidths(t *testing.T) {
	for w := 3; w < 44; w++ {
		for _, line := range strings.Split(renderMarkdown(sampleMD+"\n\nlong-word-that-needs-to-wrap **abcdefghijk** 👨‍👧", w), "\n") {
			if ansi.StringWidth(line) >= w {
				t.Errorf("width %d: %q", w, line)
				break
			}
		}
	}
	if got := ansi.Strip(renderMarkdown("hello **world**", 10)); got != "hello\nworld" {
		t.Fatal(got)
	}
	if got := renderMarkdown("&#27;[2J\x1b[2J", 80); strings.Contains(got, "\x1b") {
		t.Fatal(got)
	}
}
func TestWordRows(t *testing.T) {
	m := ui{width: 12, height: 20}
	m.input.SetValue("hello world")
	rows, i, col := m.input.rows(m.inputWidth())
	if len(rows) != 2 || rows[0].text != "hello" || rows[1].text != "world" || i != 1 || col != 5 {
		t.Fatal(rows, i, col)
	}
	m.input.vertical(m.inputWidth(), -1)
	if m.input.left != "hello" {
		t.Fatal(m.input)
	}
	m.input.vertical(m.inputWidth(), 1)
	if m.input.left != "hello world" {
		t.Fatal(m.input)
	}
	if !strings.Contains(ansi.Strip(m.userBlock(m.input.Value())), " hello     \n world") {
		t.Fatal(m.userBlock(m.input.Value()))
	}
}
func TestMarkdownFenceBoundaries(t *testing.T) {
	var b markdownBuffer
	for _, tc := range [][2]string{{"````txt\n", ""}, {"    keep indent\n", "txt\n│     keep indent"}, {"```\n", "│ ```"}, {"\n", "│ "}, {"````still code\n", "│ ````still code"}, {"````\n", ""}} {
		if got := ansi.Strip(b.feed(tc[0], 40, false)); got != tc[1] {
			t.Fatalf("%q: got %q want %q", tc[0], got, tc[1])
		}
	}
	if got := ansi.Strip(b.feed("~~~\nunfinished", 40, true)); got != "│ unfinished" {
		t.Fatal(got)
	}
	if got := ansi.Strip(renderMarkdown("```\n    abcdefghijkl\n```", 13)); got != "│     abcdef\n│ ghijkl" {
		t.Fatal(got)
	}
}
func TestMarkdownLookahead(t *testing.T) {
	var b markdownBuffer
	for _, line := range []string{"File | Status\n", "---|---\n", "foo | ready\n"} {
		if got := b.feed(line, 30, false); got != "" {
			t.Fatal(got)
		}
	}
	if got := ansi.Strip(b.feed("\n", 30, false)); !strings.Contains(got, "│ foo  │ ready  │") {
		t.Fatal(got)
	}
	if got := b.feed("Heading\n===\n", 30, false); got != bold+accent+"Heading"+reset {
		t.Fatal(got)
	}
	if got := ansi.Strip(b.feed("After\n# Heading\n", 30, false)); got != "After\n\nHeading" {
		t.Fatal(got)
	}
}
func TestMarkdownWrappedStyle(t *testing.T) {
	got := renderMarkdown("> **hello world**", 10)
	if !strings.Contains(got, bold+"hello"+reset+"\n") || !strings.HasSuffix(got, bold+"world"+reset) {
		t.Fatalf("%q", got)
	}
}
func TestMarkdownPalette(t *testing.T) {
	got := renderMarkdown("`inline`\n\n```go\nfunc demo() { println(\"hi\", 42) } // note\n```", 80)
	for _, want := range []string{accent + "inline", accent + "func", accent + "demo", lightGray + "\"", lightGray + "42", muted + "//"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}
func BenchmarkMarkdownStreamList(b *testing.B) {
	for _, size := range []struct {
		name string
		n    int
	}{{"100", 100}, {"1000", 1000}, {"10000", 10000}} {
		b.Run(size.name, func(b *testing.B) {
			for b.Loop() {
				var buf markdownBuffer
				for i := 0; i < size.n; i++ {
					buf.feed("- item with some **text**\n", 120, false)
				}
				buf.feed("", 120, true)
			}
		})
	}
}
func checkStream(t *testing.T, src string) {
	t.Helper()
	for _, w := range []int{17, 80} {
		want := renderMarkdown(src, w) + "\n"
		for _, step := range []int{1, 7, len(src)} {
			m := ui{width: w}
			var out strings.Builder
			for i := 0; i < len(src); i += step {
				out.WriteString(m.reply(src[i:min(i+step, len(src))], false))
			}
			out.WriteString(m.flush())
			if out.String() != want {
				t.Fatalf("%q width %d step %d: got %q want %q", src, w, step, out.String(), want)
			}
		}
	}
}
func TestStreamList(t *testing.T) {
	for _, src := range []string{"8. a\n1. **b**\n1. c\n1. d\n\n# After\n", "Intro\n\n- [x] test\n  more text\n  - nested\n  - two\n- [ ] next\n- last", "- 🍎\n\n- two\n\n  body\n- three\n+ new\n+ next\n", "1) a\n2) b\n3) c\n"} {
		checkStream(t, src)
	}
}
func TestStreamCode(t *testing.T) {
	for _, src := range []string{"~~~\n~~~\n", "~~~unknownxyz\nhello\n\n  world\n~~~~\n# Next\n", "  ```txt\n    abc\n\txyz\n  ```\n\nAfter", "- a\n- b\n```\none\ntwo\n```\n- c\n- d\n", "```\nhello\nworld", "```\nhello\n", "```go\n/* hello\nworld */\n```"} {
		checkStream(t, src)
	}
	var b markdownBuffer
	if got := b.feed("```go\n/* hi\nthere */\n", 80, false); got != "" {
		t.Fatal(got)
	}
}
func TestStreamQuote(t *testing.T) {
	var m ui
	m.width = 80
	if s := ansi.Strip(m.reply("> first\n>\n", false)); s != "│ first\n" {
		t.Fatal(s)
	}
	if s := ansi.Strip(m.reply("> second\n>\n# Title\n", false)); s != "│ second\n\nTitle\n" {
		t.Fatal(s)
	}
	for _, src := range []string{"> first\n>\n> second\n>\n> third", "> first\n>\n>\n> second\n>\n", "> first\n>\n\nAfter", "> first\n>\n# Title\n", "> first\n>\n> - nested\n> - list\n", "> ```go\n> a\n>\n> b\n> ```\n"} {
		checkStream(t, src)
	}
}
