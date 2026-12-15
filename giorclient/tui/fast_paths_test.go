package tui

import (
	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
	"reflect"
	"strings"
	"testing"
)

func TestBufferedFrames(t *testing.T) {
	m := ui{width: 120, tracker: &tracker{}}
	check := func(kind, s string, want bool) {
		t.Helper()
		if _, draw := m.eventFrame(g.Event{Kind: kind, Text: s}); draw != want {
			t.Fatalf("%s %q: redraw=%v", kind, s, draw)
		}
	}
	check("turn.started", "", true)
	check("text.delta", "a", true)
	check("text.delta", "b", false)
	check("reasoning.delta", "", false)
	check("reasoning.delta", "thinking", true)
	check("reasoning.delta", "more", false)
	check("text.delta", "c", true)
	check("step.started", "", true)
	check("text.delta", "d", true)
	check("text.delta", "e", false)
	check("text.delta", "\n\n", true)
}
func TestComposerCache(t *testing.T) {
	m := ui{width: 12}
	check := func() {
		t.Helper()
		got, i, x := m.composerRows(m.input)
		want, j, y := m.input.rows(m.inputWidth())
		if !reflect.DeepEqual(got, want) || i != j || x != y {
			t.Fatal("stale composer layout")
		}
	}
	m.input.SetValue("hello world")
	check()
	check()
	m.input.edit(key{name: "left"})
	check()
	m.width = 30
	check()
	m.input.SetValue("other words")
	check()
}
func BenchmarkHistoryList(b *testing.B) {
	s := strings.Repeat("- item with some **text**\n", 1000)
	for b.Loop() {
		renderMarkdown(s, 120)
	}
}
func BenchmarkUnchangedComposer(b *testing.B) {
	m := ui{width: 120, height: 40}
	m.input.SetValue(strings.Repeat("some text ", 10000))
	var d display
	d.draw(&m, "")
	for b.Loop() {
		d.draw(&m, "")
	}
}
func TestNativeInput(t *testing.T) {
	m := ui{width: 80, height: 24}
	var d display
	d.draw(&m, "")
	start := d.col
	check := func(k key, offset int, text string) {
		t.Helper()
		m.update(k)
		frame := d.draw(&m, "")
		if frame == "" || d.col != start+offset || ansi.Strip(frame) != text {
			t.Fatalf("key %q: offset=%d frame=%q", k.name, d.col-start, frame)
		}
		if got := d.draw(&m, ""); got != "" {
			t.Fatalf("stale frame: %q", got)
		}
	}
	check(key{name: "я", text: "я"}, 1, "я")
	check(key{name: "left"}, 0, "")
	check(key{name: "right"}, 1, "")
	check(key{name: "backspace"}, 0, " ")
	m.input.InsertString("界")
	if got := d.draw(&m, ""); d.col != start+2 || !strings.Contains(got, "界") {
		t.Fatalf("wide fallback: %q", got)
	}
}
