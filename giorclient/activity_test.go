package main

import (
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestActivityAndSteering(t *testing.T) {
	dir := t.TempDir()
	release := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			args, _ := json.Marshal(map[string]string{"code": `write('x','a\nb\n');edit('x','b','c\nd');assert(not pcall(edit,'x','missing','something'));print(read('x'),docs('grep'));assert(not pcall(read,'missing'))
assert(#ls()>0 and glob('x')[1]=='x')
append('x','e\n'); remove('x')
assert(decode_json(encode_json('private'))=='private')`})
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"lua","arguments":%q}}]}}]}`+"\n\n", args)
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	ctx := t.Context()
	if err := g.SaveProvider(ctx, dir, g.Provider{Name: "demo", Protocol: "chat", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	m, err := newUI(ctx, g.Options{Home: dir, CWD: dir, Provider: "demo", Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	m.width = 80
	m.height = 24
	send := func(text string) { m.input.SetValue(text); m.update(key{name: "enter"}) }
	wait := func(kind string) g.Event {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case e, ok := <-m.events:
				if !ok || e.Kind == "error" {
					t.Fatalf("unexpected event: %+v", e)
				}
				m.event(e)
				if e.Kind == kind {
					return e
				}
			case <-deadline:
				t.Fatal(kind)
			}
		}
	}
	m.input.InsertMention("guide", "/docs/guide.md")
	m.update(key{name: "enter"})
	if e := wait("input.accepted"); e.Text != "@/docs/guide.md" {
		t.Fatal(e.Text)
	}
	m.input.InsertString("adjust ")
	m.input.InsertMention("skill", "/docs/my skill.md")
	m.update(key{name: "enter"})
	m.update(key{name: "enter"})
	if m.input.Value() != `adjust @"/docs/my skill.md"` || !strings.Contains(ansi.Strip(promptText(m)), " sec · steering...") || len(m.history) != 2 {
		t.Fatal(m.input, m.history, promptText(m))
	}
	close(release)
	if e := wait("tool.finished"); !strings.HasPrefix(e.Text, "a\nc\nd\n") {
		t.Fatal(e.Text)
	}
	if p := m.tracker.snapshot(); p.current != "decode_json" || p.operation != 12 || p.removed != 5 || p.added != 5 {
		t.Fatalf("%+v", p)
	}
	if e := wait("input.accepted"); e.Text != `adjust @"/docs/my skill.md"` {
		t.Fatal(e.Text)
	}
	if m.input.Value() != "" || m.steering != "" {
		t.Fatal(m.input)
	}
	wait("turn.finished")
	m.input.InsertMention("draft", "/docs/draft")
	m.update(key{name: "ctrl+p"})
	if !strings.Contains(promptText(m), accent+"@skill") {
		t.Fatal(m.input)
	}
	m.update(key{name: "ctrl+n"})
	if !strings.Contains(promptText(m), accent+"@draft") {
		t.Fatal(m.input)
	}
	send("again")
	wait("turn.finished")
	if m.tracker.snapshot() != (progress{}) {
		t.Fatal("stale progress")
	}
}

func TestTurnChanges(t *testing.T) {
	m := ui{width: 80, height: 24, tracker: new(tracker)}
	m.event(g.Event{Kind: "turn.started"})
	m.tracker.latest.Store(&progress{current: "edit: main.go", added: 12, removed: 3})
	if s := ansi.Strip(promptText(&m)); !strings.Contains(s, " sec · +12/-3 · edit: main.go") {
		t.Fatal(s)
	}
	m.event(g.Event{Kind: "text.delta", Text: "Done"})
	if s := ansi.Strip(promptText(&m)); !strings.Contains(s, " sec · +12/-3 · writing...") {
		t.Fatal(s)
	}
	if s := ansi.Strip(m.event(g.Event{Kind: "turn.finished", Text: "completed"})); !strings.HasSuffix(s, " sec · +12/-3\n") {
		t.Fatal(s)
	}
}

func TestStatus(t *testing.T) {
	m := ui{width: 80, height: 24, busy: true, started: time.Now(), tracker: new(tracker)}
	check := func(want string) {
		t.Helper()
		if s := ansi.Strip(promptText(&m)); !strings.Contains(s, " sec · "+want) {
			t.Fatal(s)
		}
	}
	check("thinking...")
	m.event(g.Event{Kind: "text.delta", Text: "First"})
	check("writing...")
	m.tracker.info(t.Context(), []any{"start", "read", "a.go", "."})
	m.tracker.info(t.Context(), []any{"finish", true})
	if s := ansi.Strip(promptText(&m)); !strings.Contains(s, " sec · read: a.go") {
		t.Fatal(s)
	}
	for _, kind := range []string{"input.accepted", "input.rejected"} {
		m.steering = "queued"
		m.input.SetValue("queued")
		if kind == "input.accepted" {
			m.input.SetValue("edited")
		}
		m.event(g.Event{Kind: kind, Text: "queued"})
		if m.input.Value() == "" || m.steering != "" {
			t.Fatal(kind)
		}
	}
	s := ansi.Strip(footer(g.Info{Usage: g.Usage{Input: 635804, Output: 12227, Cached: 485248, CacheBase: 545222, Context: 32647}}, 80))
	if !strings.HasSuffix(s, "↑635K ↓12K C89% CTX32K") {
		t.Fatal(s)
	}
	for _, tc := range []struct {
		a, b        string
		minus, plus int
	}{{"a\nb\nc", "x\nb\ny", 2, 2}, {"", "new", 0, 1}, {"a\nb\n", "", 2, 0}, {"a", "a", 0, 0}} {
		if minus, plus := lineChanges(t.Context(), tc.a, tc.b); minus != tc.minus || plus != tc.plus {
			t.Fatal(tc, minus, plus)
		}
	}
}
func TestReasoningStatus(t *testing.T) {
	m := ui{width: 90, height: 24, tracker: new(tracker)}
	send := func(kind, text string) string {
		t.Helper()
		out := m.event(g.Event{Kind: kind, Text: text})
		if strings.Contains(out, "private") {
			t.Fatal(out)
		}
		return out
	}
	check := func(want string) {
		t.Helper()
		lines, _ := m.layout()
		if !strings.HasSuffix(ansi.Strip(lines[0]), " · "+want) {
			t.Fatalf("%q", lines[0])
		}
	}
	send("turn.started", "")
	send("reasoning.delta", "private\n")
	send("reasoning.delta", "\t pre\x07")
	send("reasoning.delta", "view")
	check("reasoning: private preview")
	m.steering = "update"
	check("steering...")
	m.steering = ""
	send("text.delta", "answer")
	check("writing...")
	send("reasoning.delta", "private")
	send("tool.started", "secret")
	m.tracker.latest.Store(&progress{operation: 1, current: "read: file"})
	send("tool.finished", "")
	send("step.finished", "")
	send("step.started", "")
	check("read: file")
	send("reasoning.delta", "more")
	check("reasoning: more")
	send("error", "test")
	check("read: file")
	send("reasoning.delta", "private")
	send("turn.finished", "cancelled")
	if m.last != "answer" || len(m.reasoning) != 0 {
		t.Fatal(m.last)
	}
	m.tracker.latest.Store(&progress{})
	send("turn.started", "")
	check("thinking...")
}

func TestReasoningResize(t *testing.T) {
	m := ui{height: 24}
	m.event(g.Event{Kind: "turn.started"})
	m.event(g.Event{Kind: "reasoning.delta", Text: strings.Repeat("界", 10000) + "end"})
	if len(m.reasoning) > 4096 {
		t.Fatal(len(m.reasoning))
	}
	for m.width = 2; m.width <= 100; m.width++ {
		lines, _ := m.layout()
		s := ansi.Strip(lines[0])
		if ansi.StringWidth(s) >= m.width || (m.width >= 35 && (!strings.Contains(s, "reasoning: …") || !strings.HasSuffix(s, "end"))) {
			t.Fatalf("%d: %q", m.width, s)
		}
	}
}
