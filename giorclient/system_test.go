package main

import (
	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
	"testing"
)

func TestSystemFrames(t *testing.T) {
	m, err := newUI(t.Context(), g.Options{Home: t.TempDir(), Lua: `assert(require("gior").helpers.docs("commands"):find("/model"))`})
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
		if strings.Count(frames, "# model changed to "+name) != 1 {
			t.Fatal(frames)
		}
	}
	for _, tc := range [][3]string{{"warning", "# test", "# test"}, {"error", "bad", "# error: bad"}, {"turn.finished", "failed", ""}, {"turn.finished", "failed", "# failed"}} {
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
		{"stream.retry", "1/3", "\n# Reconnecting... 1/3\n"},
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
