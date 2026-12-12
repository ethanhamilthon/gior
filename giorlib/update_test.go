package giorlib

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPatchQueue(t *testing.T) {
	ctx := t.Context()
	var log strings.Builder
	recorded := make(chan struct{})
	a, ch, err := Start(ctx, Options{Package: LuaPackage{"record": func(_ context.Context, args []any) (any, error) {
		log.WriteString(args[0].(string))
		if args[0] == "update.title;" {
			close(recorded)
		}
		return nil, nil
	}}, Home: t.TempDir(), Provider: "old", Model: "m", Effort: "high", Lua: `local g=require('gior');local record=require('client').record
 g.on('update.provider',function(e)
 record('exact;');assert(not pcall(g.update,{title='bad',bogus=1}));assert(not pcall(g.update,{title=false}));g.update({title='nested'});record(g.session().title..';') end)
 g.on('update.*',function(e) record(e.kind..';') end)`})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	wait(t, ch, "session.started")
	if err = a.Update(ctx, Settings{Provider: "new"}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range strings.Fields("update.provider update.model update.effort session.updated update.title session.updated") {
		select {
		case ev := <-ch:
			if ev.Kind != kind {
				t.Fatal(ev)
			}
		case <-time.After(time.Second):
			t.Fatal(kind)
		}
	}
	if err = a.Update(ctx, Settings{Title: "nested"}); err != nil || len(ch) != 0 {
		t.Fatal(err)
	}
	before := a.Info()
	a.db.Close()
	if a.Update(ctx, Settings{Title: "bad"}) == nil || before != a.Info() || len(ch) != 0 {
		t.Fatal("rollback")
	}
	receive(t, recorded)
	a.Close()
	if log.String() != "exact;nested;update.provider;update.model;update.effort;update.title;" {
		t.Fatal(log.String())
	}
}
func TestBusyPatch(t *testing.T) {
	started := make(chan struct{})
	resume := make(chan struct{})
	_, a, ch := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-resume:
		case <-r.Context().Done():
			return
		}
		fmt.Fprintln(w, "data: [DONE]")
	})
	ctx := t.Context()
	a.Prompt(ctx, "hi")
	<-started
	if !errors.Is(a.Update(ctx, Settings{Title: "bad", Model: "new"}), ErrBusy) || a.Info().Title != "hi" {
		t.Fatal(a.Info())
	}
	if err := a.Update(ctx, Settings{Title: "manual"}); err != nil {
		t.Fatal(err)
	}
	close(resume)
	wait(t, ch, "turn.finished")
	if a.Info().Title != "manual" {
		t.Fatal(a.Info())
	}
}
func TestAutorename(t *testing.T) {
	for _, mode := range []string{"ok", "fail", "manual", "delayed"} {
		t.Run(mode, func(t *testing.T) {
			o, old, _ := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "data: [DONE]") })
			old.Close()
			o.Lua = `local g=require('gior');g.llm=function() if '` + mode + `'=='fail' then error('failed') end;return 'A generated title' end; dofile('../plugins/autorename/init.lua')`
			held, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
			if mode == "delayed" {
				o.Package = LuaPackage{"hold": func(ctx context.Context, _ []any) (any, error) {
					close(held)
					select {
					case <-release:
					case <-ctx.Done():
					}
					return "A generated title", ctx.Err()
				}, "done": func(context.Context, []any) (any, error) { close(finished); return nil, nil }}
				o.Lua = `local g,c=require('gior'),require('client');g.llm=c.hold;dofile('../plugins/autorename/init.lua');g.on('prompt',c.done)`
			}
			ctx := t.Context()
			a, ch, err := Start(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			want := "A generated title"
			if mode == "fail" {
				want = "fallback"
			}
			if mode == "manual" {
				want = "manual"
				a.Update(ctx, Settings{Title: want})
			}
			a.Prompt(ctx, "fallback")
			wait(t, ch, "turn.finished")
			if mode == "delayed" {
				receive(t, held)
				want = "manual"
				if err := a.Update(ctx, Settings{Title: want}); err != nil {
					t.Fatal(err)
				}
				close(release)
				receive(t, finished)
				o.Lua = ""
			}
			if mode == "ok" && a.Info().Title != want {
				wait(t, ch, "update.title")
			}
			snap, err := GetSession(ctx, o.Home, a.Info().ID)
			if err != nil || snap.Info.Title != want {
				t.Fatal(err, a.Info())
			}
			a.Update(ctx, Settings{Title: "after"})
			o.ID = a.Info().ID
			a.Close()
			b, events, err := Start(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			b.Prompt(ctx, "next")
			wait(t, events, "turn.finished")
			if b.Info().Title != "after" {
				t.Fatal(b.Info())
			}
		})
	}
}
