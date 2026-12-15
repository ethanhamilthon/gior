package tui

import (
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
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
			args, _ := json.Marshal(map[string]string{"code": `write('x','a\nb\n');edit('x','b','c\nd');assert(not pcall(edit,'x','missing','something'));print(read('x'));assert(not pcall(read,'missing'))
assert(#ls()>0 and glob('x')[1]=='x')
append('x','e\n'); remove('x')
assert(decode_json(encode_json('private'))=='private')`})
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"lua","arguments":%q}}]}}]}`+"\n\n", args)
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		}
		fmt.Fprint(w, `data: {"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":25,"prompt_tokens_details":{"cached_tokens":50}}}`+"\n\ndata: [DONE]\n\n")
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
	rt, err := g.Open(g.Options{Database: dir + "/main.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.SaveProvider(ctx, g.Provider{Name: "demo", Protocol: "chat", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	m, err := newUI(ctx, client.Options{Home: dir, CWD: dir, Provider: "demo", Model: "model"})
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
	if m.input.Value() != `adjust @"/docs/my skill.md"` || !strings.Contains(ansi.Strip(promptText(m)), " · thinking...") || len(m.history) != 2 {
		t.Fatal(m.input, m.history, promptText(m))
	}
	close(release)
	if e := wait("tool.finished"); !strings.HasPrefix(e.Text, "a\nc\nd\n") {
		t.Fatal(e.Text)
	}
	if p := m.tracker.snapshot(); p.removed != 5 || p.added != 5 {
		t.Fatalf("%+v", p)
	}
	checkUsage := func(want string) {
		t.Helper()
		wait("step.finished")
		if !m.busy || !strings.Contains(ansi.Strip(promptText(m)), want) {
			t.Fatalf("want %q during turn: %s", want, promptText(m))
		}
	}
	checkUsage("↑100 ↓25 C50%/50% CTX125")
	if e := wait("input.accepted"); e.Text != `adjust @"/docs/my skill.md"` {
		t.Fatal(e.Text)
	}
	if m.input.Value() != "" || m.steering != "" {
		t.Fatal(m.input)
	}
	checkUsage("↑200 ↓50 C50%/50% CTX125")
	wait("turn.finished")
	if m.stepUsage != nil {
		t.Fatal("stale step usage")
	}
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
	m.tracker.latest.Store(&progress{added: 12, removed: 3})
	if s := ansi.Strip(promptText(&m)); !strings.Contains(s, "+12/-3") || strings.Contains(s, "main.go") {
		t.Fatal(s)
	}
	m.event(g.Event{Kind: "text.delta", Text: "Done"})
	if s := ansi.Strip(promptText(&m)); !strings.Contains(s, "+12/-3") || strings.Contains(s, "main.go") {
		t.Fatal(s)
	}
	if s := ansi.Strip(m.event(g.Event{Kind: "turn.finished", Text: "completed"})); !strings.Contains(s, "+12/-3") {
		t.Fatal(s)
	}
}

func TestFormatElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0 ms", 42 * time.Millisecond: "42 ms", time.Second - 1: "999 ms", time.Second: "1 sec", 2*time.Second - 1: "1 sec", 2 * time.Second: "2 sec",
	} {
		if got := formatElapsed(d); got != want {
			t.Errorf("formatElapsed(%v) = %q, want %q", d, got, want)
		}
	}
}

var milliseconds = regexp.MustCompile(`\b[0-9]{1,3} ms\b`)

func TestStatus(t *testing.T) {
	m := ui{width: 80, height: 24, tracker: new(tracker)}
	check := func(want string) {
		t.Helper()
		if s := milliseconds.ReplaceAllString(ansi.Strip(promptText(&m)), "N ms"); !strings.Contains(s, want) {
			t.Fatal(s)
		}
	}
	m.event(g.Event{Kind: "turn.started"})
	check("thinking... N ms")
	m.event(g.Event{Kind: "text.delta", Text: "First"})
	m.event(g.Event{Kind: "text.delta", Text: strings.Repeat("я", 512)})
	check("writing... N ms · 1.0 KB")
	m.event(g.Event{Kind: "tool.streaming"})
	m.phaseStarted = time.Now().Add(-5 * time.Second)
	check("writing... 5 sec")
	m.event(g.Event{Kind: "tool.started"})
	check("coding... N ms")
	m.phaseStarted = time.Now().Add(-5 * time.Second)
	m.tracker.info(t.Context(), []any{"start", "read", "a.go", "."})
	m.tracker.info(t.Context(), []any{"finish", true})
	check("coding... (read) 5 sec")
	m.tracker.info(t.Context(), []any{"start", "sh", "go test ./...", "."})
	check("coding... (read, bash) 5 sec")
	m.tracker.info(t.Context(), []any{"finish", false})
	check("coding... (read, bash) 5 sec")
	for _, op := range []string{"grep", "read", "grep", "grep"} {
		m.tracker.info(t.Context(), []any{"start", op, "a.go", "."})
		m.tracker.info(t.Context(), []any{"finish", true})
	}
	check("coding... (2 read, bash, 3 grep) 5 sec")
	m.event(g.Event{Kind: "step.finished"})
	m.event(g.Event{Kind: "step.started"})
	m.event(g.Event{Kind: "tool.streaming"})
	check("writing... N ms")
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
		if !strings.HasSuffix(milliseconds.ReplaceAllString(ansi.Strip(lines[0]), "N ms"), " · "+want) {
			t.Fatalf("%q", lines[0])
		}
	}
	send("turn.started", "")
	send("reasoning.delta", "private\n")
	send("reasoning.delta", "\t pre\x07")
	m.phaseStarted = time.Now().Add(-5 * time.Second)
	send("reasoning.delta", strings.Repeat("я", 512))
	check("reasoning... 5 sec · 1.0 KB")
	m.steering = "update"
	check("reasoning... 5 sec · 1.0 KB")
	m.steering = ""
	send("text.delta", "answer")
	check("writing... N ms · 0.0 KB")
	send("reasoning.delta", "private")
	send("tool.started", "secret")
	check("coding... N ms")
	send("tool.finished", "")
	send("step.finished", "")
	send("step.started", "")
	check("thinking... N ms")
	send("reasoning.delta", "more")
	check("reasoning... N ms · 0.0 KB")
	send("error", "test")
	check("reasoning... N ms · 0.0 KB")
	send("reasoning.delta", "private")
	send("turn.finished", "cancelled")
	if m.last != "answer" {
		t.Fatal(m.last)
	}
	m.tracker.latest.Store(&progress{})
	send("turn.started", "")
	check("thinking... N ms")
}

func TestCodingResize(t *testing.T) {
	m := ui{height: 24, tracker: new(tracker)}
	m.event(g.Event{Kind: "turn.started"})
	m.event(g.Event{Kind: "tool.started"})
	m.tracker.latest.Store(&progress{calls: strings.Repeat("界", 100)})
	for m.width = 2; m.width <= 100; m.width++ {
		lines, _ := m.layout()
		s := ansi.Strip(lines[0])
		if ansi.StringWidth(s) >= m.width || (m.width >= 35 && (!strings.Contains(s, "coding...") || !strings.HasSuffix(milliseconds.ReplaceAllString(s, "N ms"), "… N ms"))) {
			t.Fatalf("%d: %q", m.width, s)
		}
	}
}
func TestStopTurn(t *testing.T) {
	var shell atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shell.Load() {
			args, _ := json.Marshal(map[string]string{"code": `sh("touch started; sleep 30")`})
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"lua","arguments":%q}}]}}]}`+"\n\ndata: [DONE]\n\n", args)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	m, err := newUI(t.Context(), client.Options{Home: dir, CWD: dir, Provider: "demo", Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	if err := m.a.SaveProvider(t.Context(), g.Provider{Name: "demo", Protocol: "chat", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 80, 24
	send := func(text string) { m.input.SetValue(text); m.update(key{name: "enter"}) }
	wait := func(kind string) g.Event {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case e, ok := <-m.events:
				if !ok || e.Kind == "error" {
					t.Fatalf("waiting for %s: %+v", kind, e)
				}
				m.event(e)
				if e.Kind == kind {
					return e
				}
			case <-deadline:
				t.Fatal("timeout waiting for", kind)
			}
		}
	}
	for _, action := range []string{"esc", "completion", "picker", "/stop", "/st"} {
		send("start")
		wait("text.delta")
		switch action {
		case "/stop", "/st":
			send(action)
		default:
			if action == "completion" {
				m.input.SetValue("/mo")
			}
			if action == "picker" {
				send("/effort")
			}
			m.update(key{name: "esc"})
		}
		if e := wait("turn.finished"); e.Text != "stopped" || m.busy {
			t.Fatalf("%s: %+v", action, e)
		}
		if m.pick != nil {
			m.update(key{name: "esc"})
		}
	}
	shell.Store(true)
	for _, action := range []string{"esc", "/stop"} {
		send("start")
		wait("tool.started")
		deadline := time.Now().Add(3 * time.Second)
		for os.Remove(dir+"/started") != nil {
			if time.Now().After(deadline) {
				t.Fatal("shell did not start")
			}
			time.Sleep(5 * time.Millisecond)
		}
		if action == "esc" {
			m.update(key{name: "esc"})
		} else {
			send(action)
		}
		if e := wait("turn.finished"); e.Text != "stopped" || m.busy {
			t.Fatalf("shell %s: %+v", action, e)
		}
	}
	send("/stop")
	if m.busy {
		t.Fatal("idle /stop started a turn")
	}
}
