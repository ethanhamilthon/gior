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
func TestRetryPreview(t *testing.T) {
	m := ui{width: 80}
	var out string
	for _, e := range []g.Event{{Kind: "step.started"}, {Kind: "text.delta", Text: "bad\n\n"}, {Kind: "stream.reset"}, {Kind: "stream.retry", Text: "1/3"}, {Kind: "text.delta", Text: "ok"}, {Kind: "step.finished"}} {
		out += ansi.Strip(m.event(e))
	}
	if out != "# Reconnecting... 1/3\n\nok\n" {
		t.Fatalf("%q", out)
	}
}
