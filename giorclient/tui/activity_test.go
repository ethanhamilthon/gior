package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
)

func TestTurnProgress(t *testing.T) {
	m := ui{tracker: new(tracker)}
	event := func(kind, text string) { m.event(g.Event{Kind: kind, Text: text}) }
	event("step.started", "")
	event("reasoning.delta", "abc")
	event("tool.streaming", "lua")
	event("tool.delta", strings.Repeat("a", 10240))
	if got := ansi.Strip(m.phaseStatus()); got != "[stream 0 sec/10 KB]" {
		t.Fatal(got)
	}
	event("tool.started", "")
	event("skill.read", "one")
	event("skill.read", "two")
	event("tool.output.delta", "я")
	event("tool.output.delta", "\n")
	if m.phase != code || m.written != 3 {
		t.Fatal(m.phase, m.written)
	}
	track := func(args ...any) {
		if _, err := m.tracker.info(context.Background(), args); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"sh", "read", "send_image", "glob", "grep", "ls", "encode_json"} {
		track("start", name, "", "")
		track("finish", true)
	}
	event("tool.finished", "я\n")
	event("step.finished", "")
	event("step.started", "")
	p := m.tracker.snapshot()
	p.removed, p.added = 1, 100
	if got := ansi.Strip(p.status(m.phaseStatus(), 80)); got != "[request 0 sec] · -1/+100 · 2 skill, 2 read, 3 search, 1 bash" {
		t.Fatal(got)
	}
	if got := ansi.Strip(p.status("✓ 47 sec", 28)); got != "✓ 47 sec · -1/+100 · 2 skill" {
		t.Fatal(got)
	}
	track("reset")
	if m.tracker.snapshot() != (progress{}) {
		t.Fatal("turn counters not reset")
	}
}
