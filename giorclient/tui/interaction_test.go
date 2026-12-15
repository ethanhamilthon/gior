package tui

import (
	"context"
	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
	"testing"
	"time"
)

func TestQueuedInteraction(t *testing.T) {
	m := ui{width: 60, height: 16, ctx: t.Context(), requests: make(chan *interaction)}
	m.input.InsertString("original")
	mod := m.module()
	cc := g.CallContext{Context: t.Context()}
	done := make(chan any, 2)
	ask := func(op string, args ...any) {
		go func() {
			v, err := mod[op](cc, args)
			if err != nil {
				v = err
			}
			done <- v
		}()
		m.receive(<-m.requests)
		m.nextRequest()
	}
	ask("pick", "Choose", []any{"one", "two"})
	ask("ask", "Your **name**")
	m.respond(key{name: "down"})
	m.respond(key{name: "enter"})
	if got := <-done; got != 2 {
		t.Fatal(got)
	}
	m.nextRequest()
	rows, _ := m.layout()
	if !strings.Contains(strings.Join(rows, ""), "name") {
		t.Fatal(rows)
	}
	m.respond(key{name: "esc"})
	if got := <-done; got != nil {
		t.Fatal(got)
	}
	if m.input.raw() != "original" {
		t.Fatal(m.input)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cc.Context = ctx
	ask("ask", "Stop")
	cancel()
	if got := <-done; got != context.Canceled {
		t.Fatal(got)
	}
}
func TestRepaintIncludesInputPadding(t *testing.T) {
	m := ui{width: 60, height: 16}
	var d display
	d.draw(&m, "")
	m.repaintInput = true
	if got := strings.Count(d.draw(&m, ""), defaults.surface); got != 3 {
		t.Fatalf("repainted %d field rows, want both padding rows and editor", got)
	}
}
func TestInlineCommandDraft(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	m := ui{ctx: ctx, requests: make(chan *interaction), width: 80, height: 20}
	o := client.Options{Mode: "tui", Home: t.TempDir(), CWD: t.TempDir(), Module: m.module()}
	a, err := client.Open(ctx, o)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer a.Close()
	defer cancel()
	m.a = a
	if err = a.Select(ctx, o); err != nil {
		t.Fatal(err)
	}
	draft := editor{left: "Before\n", right: "after"}
	m.input = draft
	m.input.InsertString("/conn")
	result := m.update(key{name: "enter"})
	wait, ok := result.(func() any)
	if !ok {
		t.Fatalf("expected command, got %v", result)
	}
	next := func(op string) {
		t.Helper()
		select {
		case q := <-m.requests:
			m.receive(q)
			m.nextRequest()
			if q.op != op {
				t.Fatalf("got %s, want %s", q.op, op)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	next("ask")
	m.update(key{text: "example"})
	m.update(key{name: "enter"})
	next("pick")
	m.update(key{name: "esc"})
	if done := wait().(finished); done.err != nil {
		t.Fatal(done.err)
	} else {
		m.update(done)
	}
	if m.input != draft || m.active != nil || m.pick != nil {
		t.Fatalf("draft: %+v", m.input)
	}
	m.input.InsertString("src/main.go")
	if m.slash() != nil {
		t.Fatal("path activated commands")
	}
	m.input.InsertString(" /eff")
	if m.slash() == nil {
		t.Fatal("no inline menu")
	}
	m.update(key{name: "esc"})
	if m.input.left != draft.left+"src/main.go " || m.input.right != draft.right {
		t.Fatal(m.input)
	}
}
func TestInteractionLayout(t *testing.T) {
	for _, op := range []string{"ask", "pick"} {
		m := ui{width: 60, height: 20}
		q := &interaction{ctx: t.Context(), op: op, args: []any{"**Title**", []any{"one", "two"}}}
		m.receive(q)
		m.nextRequest()
		rows, _ := m.layout()
		if m.cursorRow != 1 || !strings.HasPrefix(rows[2], defaults.surface) || rows[3] != "" || strings.TrimSpace(ansi.Strip(rows[4])) != "Title" || rows[5] != "" {
			t.Fatalf("%s: %q", op, rows)
		}
		if op == "ask" && len(rows) != 7 {
			t.Fatal(rows)
		}
		if op == "pick" && (len(rows) != 10 || ansi.Strip(rows[6]) != "> one" || rows[8] != "") {
			t.Fatal(rows)
		}
		q.args[0] = strings.Repeat("long title ", 50)
		for h := 3; h <= 22; h++ {
			m.height = h
			rows, _ = m.layout()
			if len(rows) > h-2 || !strings.HasPrefix(rows[m.cursorRow], defaults.surface) {
				t.Fatalf("height %d: %q", h, rows)
			}
			if op == "pick" && h >= 5 && !strings.Contains(ansi.Strip(strings.Join(rows, "\n")), "> one") {
				t.Fatalf("missing option at height %d: %q", h, rows)
			}
		}
	}
}
func TestAccent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	m := ui{ctx: ctx, requests: make(chan *interaction), width: 80, height: 20}
	o := client.Options{Mode: "tui", Home: t.TempDir(), CWD: t.TempDir(), Module: m.module(), Source: `require('gior').data.update('tui:tokens',{muted='#445566',accent='oops'})`}
	a, err := client.Open(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m.a = a
	if err = a.Select(ctx, o); err != nil {
		t.Fatal(err)
	}
	if m.palette().muted != color("#445566", false) || m.palette().accent != defaults.accent {
		t.Fatal(m.palette())
	}
	for _, keyName := range []string{"esc", "enter", "custom"} {
		m.input.InsertString("/accent")
		result := m.update(key{name: "enter"})
		wait, ok := result.(func() any)
		if !ok {
			t.Fatalf("command: %v", result)
		}
		select {
		case q := <-m.requests:
			m.receive(q)
			m.nextRequest()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if keyName != "custom" {
			m.update(key{name: "down"})
		}
		var d display
		if s := d.draw(&m, ""); !strings.Contains(s, color("#93C5FD", false)+">") || strings.Contains(s, "●") {
			t.Fatalf("preview: %q", s)
		}
		if keyName == "custom" {
			m.update(key{text: "Custom"})
			m.update(key{name: "enter"})
			select {
			case q := <-m.requests:
				m.receive(q)
				m.nextRequest()
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			m.update(key{text: "#abc123"})
			m.update(key{name: "enter"})
		} else {
			m.update(key{name: keyName})
		}
		done := wait().(finished)
		if done.err != nil {
			t.Fatal(done.err)
		}
		m.update(done)
		want := defaults.accent
		if keyName == "custom" {
			want = color("#ABC123", false)
		} else if keyName == "enter" {
			want = color("#93C5FD", false)
		}
		if m.palette().accent != want || m.palette().muted != color("#445566", false) {
			t.Fatal(m.palette())
		}
	}
}
