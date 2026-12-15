package tui

import (
	"context"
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
	if got := strings.Count(d.draw(&m, ""), fieldBG); got != 3 {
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
	draft := editor{left: "До\n", right: "после"}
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
