package main

import (
	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
	"testing"
)

func TestSystemFrames(t *testing.T) {
	m, err := newUI(t.Context(), g.Options{Home: t.TempDir(), Lua: `assert(require("gior").builtin.docs("commands"):find("/model"))`})
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	m.width, m.height = 80, 24
	d := display{bottom: 1}
	frames := d.draw(m, "")
	for _, name := range []string{"direct", "picked"} {
		if name == "direct" {
			m.input.SetValue("/model direct")
		} else {
			m.update(modelList{token: m.request, ids: []string{name}})
		}
		frames += d.draw(m, "")
		v := m.update(key{name: "enter"}).(string)
		frames += d.draw(m, m.message(v))
		frames += d.draw(m, m.event(g.Event{Kind: "turn.started"}))
		frames += d.draw(m, m.event(g.Event{Kind: "turn.finished", Text: "stopped"}))
		if strings.Count(frames, "-- model changed to "+name) != 1 {
			t.Fatal(frames)
		}
	}
	for _, tc := range [][3]string{{"warning", "# test", "-- test"}, {"error", "bad", "-- error: bad"}, {"turn.finished", "failed", ""}, {"turn.finished", "failed", "-- failed"}} {
		if got := strings.TrimSpace(ansi.Strip(m.event(g.Event{Kind: tc[0], Text: tc[1]}))); got != tc[2] {
			t.Fatalf("%q", got)
		}
	}
}
func TestStepMarkdownRetry(t *testing.T) {
	m := ui{width: 80}
	for _, tc := range []struct{ kind, text, want string }{
		{"step.started", "", ""},
		{"text.delta", "# Head\nBody", "Head\n"},
		{"text.delta", "\n\nunfinished", "\nBody\n"},
		{"stream.reset", "", ""},
		{"stream.retry", "1/3", "\n-- Reconnecting... 1/3\n"},
		{"text.delta", "ok", ""},
		{"step.finished", "", "\nok\n"},
		{"turn.finished", "completed", ""},
	} {
		out, draw := m.eventFrame(g.Event{Kind: tc.kind, Text: tc.text})
		if ansi.Strip(out) != tc.want || (out != "" && !draw) {
			t.Fatalf("%s: got %q (draw=%v), want %q", tc.kind, out, draw, tc.want)
		}
	}
	if m.last != "ok" {
		t.Fatalf("copied reply: %q", m.last)
	}
}
func TestBusyCommands(t *testing.T) {
	m, err := newUI(t.Context(), g.Options{Home: t.TempDir(), Model: "original"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	m.event(g.Event{Kind: "turn.started"})
	for _, cmd := range []string{"/new", "/resume", "/resume other", "/quit"} {
		if _, err := m.submit(cmd); err != g.ErrBusy || m.pick != nil {
			t.Fatal(cmd, err)
		}
	}
	for _, cmd := range []string{"/connect add demo chat https://example.invalid", "/model first", "/model next", "/effort high"} {
		if _, err := m.submit(cmd); err != nil {
			t.Fatal(cmd, err)
		}
	}
	if i := m.a.Info(); i.Model != "original" || i.Provider == "demo" || i.Effort == "high" {
		t.Fatal(i)
	}
	m.event(g.Event{Kind: "turn.finished", Text: "stopped"})
	if i := m.a.Info(); i.Model != "next" || i.Provider != "demo" || i.Effort != "high" {
		t.Fatal(i)
	}
}

func TestRedrawAfterMultilineSubmit(t *testing.T) {
	m := ui{width: 40, height: 20, tracker: new(tracker)}
	var d display
	text := strings.Repeat("these words ", 12) + "\n\nlast line"
	m.input.SetValue(text)
	d.draw(&m, "")
	m.input.Reset()
	d.draw(&m, "")
	frame := d.draw(&m, m.event(g.Event{Kind: "input.accepted", Text: text}))
	if !strings.Contains(frame, "\x1b[18;1H\x1b[K"+fieldBG+spaces(39)+reset) {
		t.Fatalf("missing input repaint: %q", frame)
	}
}
func TestStreamingLua(t *testing.T) {
	m, err := newUI(t.Context(), g.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	m.width, m.height = 80, 24
	m.event(g.Event{Kind: "turn.started"})
	m.event(g.Event{Kind: "tool.streaming"})
	if !strings.Contains(promptText(m), "streaming lua...") {
		t.Fatal(promptText(m))
	}
	m.event(g.Event{Kind: "stream.reset"})
	if m.streamingLua {
		t.Fatal("stale tool status")
	}
}
