package giorlib

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("gate timed out")
		panic("unreachable")
	}
}

func TestAsyncPrompts(t *testing.T) {
	ctx := t.Context()
	first := make(chan struct{})
	next := make(chan struct{})
	var requests atomic.Int32
	o, old, _ := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(first)
			select {
			case <-next:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprintln(w, "data: [DONE]")
	})
	old.Close()
	entered := make(chan struct{})
	release := make(chan struct{})
	var got []string
	o.Package = LuaPackage{
		"block": func(ctx context.Context, _ []any) (any, error) {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, ctx.Err()
		},
		"record": func(_ context.Context, args []any) (any, error) {
			got = append(got, fmt.Sprint(args...))
			return nil, nil
		},
	}
	o.Lua = `local g,c=require('gior'),require('client')
 g.on('startup.finished',function(e)
 assert(type(e.status)=='table' and not pcall(g.on,'late',print) and not pcall(g.docs,'late','late'))
 c.record(e.kind) end)
 for _,k in ipairs{'app.started','session.started','input.accepted','input.rejected','turn.finished','session.closed','app.quit'} do
 g.on(k,function(e) c.record(e.kind) end) end
 local first=true
 g.on('prompt',function(e) if first then first=false;c.block();error('continue dispatch') end end)
 g.on('prompt',function(e) c.record(e.session_id,e.turn_id,e.text) end)`
	a, ch, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	send := func(text string) {
		if err := a.Prompt(ctx, text); err != nil {
			t.Fatal(err)
		}
	}
	send("  first\nline \t")
	receive(t, entered)
	receive(t, first)
	send("steer")
	close(next)
	want := []string{"startup.finished", "app.started", "session.started"}
	check := func(text string) string {
		e := wait(t, ch, "input.accepted")
		if e.Text != text || e.SessionID != a.Info().ID || e.TurnID == "" {
			t.Fatal(e)
		}
		want = append(want, e.SessionID+e.TurnID+text)
		return e.TurnID
	}
	id := check("  first\nline \t")
	if check("steer") != id {
		t.Fatal("new turn for steer")
	}
	wait(t, ch, "turn.finished")
	want = append(want, "turn.finished")
	send("second")
	if check("second") == id {
		t.Fatal("same turn")
	}
	wait(t, ch, "turn.finished")
	a.db.Close()
	send("failed")
	if wait(t, ch, "input.rejected").Text != "failed" {
		t.Fatal("missing rejection")
	}
	close(release)
	a.Close()
	want = append(want, "turn.finished", "turn.finished", "session.closed", "app.quit")
	if !slices.Equal(got, want) {
		t.Fatalf("%q want %q", got, want)
	}
	log, _ := os.ReadFile(filepath.Join(o.Home, "gior.log"))
	if !strings.Contains(string(log), "continue dispatch") {
		t.Fatal(string(log))
	}
}

func TestPluginWriteDuringVMWait(t *testing.T) {
	ctx := t.Context()
	held := make(chan struct{})
	waiting := make(chan struct{})
	a, ch, err := Start(ctx, Options{Home: t.TempDir(), Package: LuaPackage{"hold": func(ctx context.Context, _ []any) (any, error) {
		close(held)
		select {
		case <-waiting:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}}, Lua: `local g=require('gior')
 g.on('session.started',function(e)
 require('client').hold()
 assert(e.session.title=='New session' and g.session().title=='current')
 g.update{title='hook'} end)
 g.repl_function('rename',function() local old=g.session().title;g.update{title='export'};return old end)`})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	receive(t, held)
	if err = a.Update(ctx, Settings{Title: "current"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- a.command(ctx, func() error {
			r, err := awaitLua(a, func() (Record, error) {
				close(waiting)
				return a.tools.execute(ctx, Call{Arguments: encoded(object{"code": "print(rename())"})}), nil
			})
			if err == nil && r.Text != "hook\n" {
				return fmt.Errorf("unexpected output %q", r.Text)
			}
			return err
		})
	}()
	if err := receive(t, done); err != nil || a.Info().Title != "export" {
		t.Fatal(err, a.Info(), len(ch))
	}
}

func TestPluginShutdown(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			entered := make(chan context.Context, 1)
			release := make(chan struct{})
			done := make(chan struct{})
			hook := "app.quit"
			if timeout {
				hook = "session.closed"
			}
			a, _, err := Start(t.Context(), Options{Home: t.TempDir(), Lua: `local g=require('gior');g.on('` + hook + `',function() assert(g.session()==nil); require('client').hold() end)`, Package: LuaPackage{"hold": func(ctx context.Context, _ []any) (any, error) { entered <- ctx; <-release; return nil, nil }}})
			if err != nil {
				t.Fatal(err)
			}
			go func() { a.Close(); close(done) }()
			ctx := receive(t, entered)
			select {
			case <-done:
				t.Fatal("early close")
			default:
			}
			if timeout {
				receive(t, done)
				if ctx.Err() == nil || len(a.tools.queue) != 0 {
					t.Fatal("pending shutdown work")
				}
			}
			close(release)
			receive(t, done)
			a.tools.owners.Wait()
		})
	}
}

// A synchronous caller owns the VM and enqueues an event by writing through
// the agent. Delivery must not wait for that same VM before returning the write.
func TestSourceWriteWithQueuedHook(t *testing.T) {
	ctx := t.Context()
	entered, release := make(chan struct{}), make(chan struct{})
	a, ch, err := Start(ctx, Options{Home: t.TempDir(), Lua: `local g=require('gior')
 g.mentions(function()
   g.update{title='source'}
   require('client').hold()
   return {title=g.session().title}
 end)
 g.on('update.title',function(e) if e.new=='source' then g.update{title='hook'} end end)`, Package: LuaPackage{"hold": func(ctx context.Context, _ []any) (any, error) {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	done := make(chan error, 1)
	go func() {
		m, err := a.Mentions(ctx)
		if err == nil && m["title"] != "source" {
			err = fmt.Errorf("source saw %v", m)
		}
		done <- err
	}()
	receive(t, entered)
	if e := wait(t, ch, "update.title"); e.New != "source" {
		t.Fatal(e)
	}
	close(release)
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
	if e := wait(t, ch, "update.title"); e.New != "hook" {
		t.Fatal(e)
	}
}
