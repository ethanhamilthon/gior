package giorlib

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	ctx := t.Context()
	entered := make(chan struct{}, 1)
	r, err := Open(Options{Database: ":memory:", Client: Module{"block": func(c CallContext, _ []any) (any, error) {
		entered <- struct{}{}
		<-c.Context.Done()
		return nil, c.Context.Err()
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	load := func(name, src string) error { return r.Load(ctx, name, map[string]string{"init": src}) }
	if err = load("one", `x=15;local g=require('gior');g.command(function() error('stale') end,{ns='a',name='b',desc='old'});return {get=function()return x end}`); err != nil {
		t.Fatal(err)
	}
	if err = load("bad", `require('gior').command(print,{ns='a',name='b',desc='bad'});error('failed')`); err == nil || r.Commands()[0].Desc != "old" {
		t.Fatal(err)
	}
	if err = load("two", `local g=require('gior');assert(not x and require('one').get()==15);g.command(function(...) assert(select('#',...)==0);g.session.update{title='updated'} end,{ns='a',name='b',desc='new'});g.command(require('client').block,{ns='a',name='wait',desc='wait'})`); err != nil {
		t.Fatal(err)
	}
	cmds := r.Commands()
	id := r.Draft(Info{})
	if len(cmds) != 2 || cmds[0].Desc != "new" {
		t.Fatal(cmds)
	}
	if err = cmds[0].Run(id).Wait(); err != nil {
		t.Fatal(err)
	}
	if s, _ := r.Session(ctx, id); s.Info.Title != "updated" {
		t.Fatal(s)
	}
	e := cmds[1].Run(id)
	<-entered
	queued := cmds[0].Run(id)
	queued.Stop()
	if !errors.Is(queued.Wait(), context.Canceled) || load("x", "") != ErrBusy {
		t.Fatal("queue")
	}
	if r.Unload() != nil || e.Wait() != context.Canceled || cmds[0].Run(id).Wait() != ErrClosed {
		t.Fatal("unload")
	}
}
func TestREPL(t *testing.T) {
	r, _ := Open(Options{Database: ":memory:"})
	defer r.Close()
	if err := r.Load(t.Context(), "p", map[string]string{"init": `local g=require('gior');g.fn('inc',function(x)return x+1 end);g.skill{name='s',desc='desc',body='ok'}`}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		s := &repl{}
		tr := &Turn{id: id, ctx: t.Context(), rt: r, events: make(chan Event, 8), state: s}
		if e := s.prepare(tr); e != nil {
			t.Fatal(e)
		}
		rec := s.execute(tr, Call{Arguments: `{"Code":"assert(not x and not os);x=inc(4);print(skill('s'),x)"}`})
		if strings.TrimSpace(rec.Text) != "ok\t5" {
			t.Fatal(rec.Text)
		}
		if e := <-tr.events; e.Kind != "skill.read" || e.Text != "s" {
			t.Fatal(e)
		}
	}
}
func TestYieldDoesNotBlockOtherSession(t *testing.T) {
	ctx := t.Context()
	entered := make(chan struct{})
	release := make(chan struct{})
	r, err := Open(Options{Database: ":memory:", Client: Module{"pause": func(c CallContext, a []any) (any, error) {
		close(entered)
		select {
		case <-release:
		case <-c.Context.Done():
		}
		return "resumed", nil
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	err = r.Load(ctx, "test", map[string]string{"init": `local g=require('gior');g.fn('pause',require('client').pause);g.fn('other',function()return 'ready' end)`})
	if err != nil {
		t.Fatal(err)
	}
	run := func(id, fn string) string {
		s := &repl{}
		tr := &Turn{ctx: ctx, id: id, rt: r, state: s, events: make(chan Event, 2)}
		if err := s.prepare(tr); err != nil {
			return err.Error()
		}
		return s.execute(tr, Call{Arguments: `{"Code":"print(` + fn + `())"}`}).Text
	}
	done := make(chan string)
	go func() { done <- run("first", "pause") }()
	<-entered
	got := run("second", "other")
	close(release)
	if text := <-done; got != "ready\n" || text != "resumed\n" {
		t.Fatal(got, text)
	}
}
func TestSteeringCancel(t *testing.T) {
	turn := &Turn{ctx: t.Context()}
	queue := func() *Steering {
		s, err := turn.Steer(Input{Text: "same"})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first, second := queue(), queue()
	if !second.Cancel() || second.Cancel() || len(turn.pending) != 1 || turn.pending[0] != first.record {
		t.Fatal("wrong steering removed")
	}
	turn.pending = nil // the turn has taken the batch
	if first.Cancel() {
		t.Fatal("canceled after dequeue")
	}
}
