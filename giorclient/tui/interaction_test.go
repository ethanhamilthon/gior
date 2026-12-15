package tui

import (
	"context"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
	"testing"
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
