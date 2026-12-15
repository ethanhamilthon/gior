package tui

import (
	"context"
	"strings"
	"testing"
	"time"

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
	for _, name := range []string{"sh", "read", "send_image", "glob", "grep", "ls", "json_encode"} {
		track("start", name, "", "")
		track("finish", true)
	}
	event("tool.finished", "я\n")
	event("step.finished", "")
	event("step.started", "")
	p := m.tracker.snapshot()
	p.removed, p.added = 1, 100
	if got := ansi.Strip(p.status(defaults, m.phaseStatus(), 80)); got != "[request 0 sec] · -1/+100 · 2 skill, 2 read, 3 search, 1 bash" {
		t.Fatal(got)
	}
	if got := ansi.Strip(p.status(defaults, "✓ 47 sec", 28)); got != "✓ 47 sec · -1/+100 · 2 skill" {
		t.Fatal(got)
	}
	track("reset")
	if m.tracker.snapshot() != (progress{}) {
		t.Fatal("turn counters not reset")
	}
}

type fakeSteer struct{ canceled bool }

func (s *fakeSteer) Cancel() bool { s.canceled = true; return true }
func TestSteeringEditor(t *testing.T) {
	s := new(fakeSteer)
	m := ui{busy: true, started: time.Now(), tracker: new(tracker), width: 100, height: 16, steering: s, steerText: "go", input: editor{left: "go"}}
	lines, _ := m.layout()
	if !strings.HasSuffix(ansi.Strip(lines[0]), " · steering...") {
		t.Fatal(lines)
	}
	before := m.input
	m.input.edit(key{name: "left"})
	m.cancelEditedSteering(before)
	if s.canceled {
		t.Fatal("canceled on movement")
	}
	before = m.input
	m.input.edit(key{name: "backspace"})
	m.cancelEditedSteering(before)
	if !s.canceled || m.steering != nil || m.input.raw() != "o" {
		t.Fatal(m.input)
	}
	m.event(g.Event{Kind: "input.accepted", Text: "go"})
	if m.input.raw() != "o" {
		t.Fatal("lost edited draft")
	}
}
func TestContextProgress(t *testing.T) {
	m := ui{tracker: new(tracker)}
	m.event(g.Event{Kind: "skill.read"})
	m.event(g.Event{Kind: "drop", Change: &g.ContextChange{Images: 30}})
	m.event(g.Event{Kind: "recover", Change: &g.ContextChange{Images: 2, Outputs: 1}})
	if got := ansi.Strip(m.tracker.snapshot().status(defaults, "22 sec", 80)); got != "22 sec · 1 skill · 30 drop, 3 recover" {
		t.Fatal(got)
	}
}
