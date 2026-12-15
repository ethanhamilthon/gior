package tui

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestFrameReplay(t *testing.T) {
	var e editor
	e.InsertString("Review ")
	e.InsertMention("diff", "first\nsecond + text"+separator)
	raw := e.raw()
	if !strings.Contains(raw, "first\nsecond + text") {
		t.Fatal(raw)
	}
	m := ui{width: 80}
	display := ansi.Strip(m.userBlock(raw))
	if !strings.Contains(display, "@diff") || strings.Contains(display, "first") {
		t.Fatal(display)
	}
	e.edit(key{name: "left"})
	if e.left != "Review " {
		t.Fatal(e)
	}
	e.edit(key{name: "delete"})
	if e.raw() != "Review " {
		t.Fatal(e)
	}
}
