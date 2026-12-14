package giorlib

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pkg(name, src string) Package {
	return Package{Name: name, Files: map[string][]byte{"init.lua": []byte(src)}}
}
func drain(t *testing.T, a *Turn) string {
	t.Helper()
	var output string
	for e := range a.Event() {
		if e.Kind == "error" {
			t.Fatal(e.Text)
		}
		if e.Kind == "tool.finished" {
			output += e.Text
		}
	}
	return output
}
func TestPackagesAndReload(t *testing.T) {
	var n atomic.Int32
	r, o := fixture(t, "chat", func(w http.ResponseWriter, req *http.Request) {
		if n.Add(1)%2 == 1 {
			tool(w, `assert(not io and not os and not require and not load and not debug and not package);count=(count or 0)+1;print(count,add(3),skill('test'))`)
		} else {
			fmt.Fprintln(w, `{"choices":[{"message":{"content":"done"}}]}`)
		}
	})
	p := pkg("a", `local g=require('gior');g.data.update('public',{key=2});g.instruction('env',function()return g.session.get().cwd end);g.fn('double',require('sub.math'));g.skill({name='test',desc='skill description',body='skill body'})`)
	p.Files["sub/math.lua"] = []byte(`return function(x) return x*2 end`)
	q := pkg("b", `local g=require('gior');assert(not pcall(require,'sub.math'));g.fn('add',function(x) return g.call.double(x)+g.data.get('public').key end)`)
	ctx := t.Context()
	opts := ReloadOptions{Packages: []Package{p, q}}
	if e := r.Reload(ctx, opts); e != nil {
		t.Fatal(e)
	}
	a := begin(t, r, o)
	if s := drain(t, a); s != "1\t8\tskill body\n" {
		t.Fatal(s)
	}
	if !strings.Contains(a.state.system, o.CWD) || strings.Contains(a.state.system, "skill body") {
		t.Fatal(a.state.system)
	}
	o.SessionID = a.id
	if e := r.Reload(ctx, ReloadOptions{Packages: []Package{pkg("bad", "invalid !")}}); e == nil {
		t.Fatal("accepted invalid reload")
	}
	if s := drain(t, begin(t, r, o)); s != "2\t8\tskill body\n" {
		t.Fatal(s)
	}
	opts.Packages = append(opts.Packages, pkg("override", `require('gior').fn('add',function()return 42 end)`))
	if e := r.Reload(ctx, opts); e != nil {
		t.Fatal(e)
	}
	if s := drain(t, begin(t, r, o)); s != "3\t42\tskill body\n" {
		t.Fatal(s)
	}
}
func TestPackageScheduling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	hooks := make(chan string, 2)
	mod := Module{"wait": func(c CallContext, _ []any) (any, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, nil
	}, "mark": func(c CallContext, a []any) (any, error) { hooks <- a[0].(string); return nil, nil }}
	r, e := Open(Options{Database: ":memory:", Modules: map[string]Module{"test": mod}, Packages: []Package{pkg("tester", `local g=require('gior');local t=require('test');g.on('first',function() t.wait();t.mark('first') end);g.on('second',function() t.mark('second') end);g.fn('quick',function() return 7 end)`)}})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	for _, kind := range []string{"first", "second"} {
		r.registry.notify(nil, Info{}, Event{Kind: kind})
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	v, e := r.registry.functions["quick"].invoke(CallContext{Context: ctx, Runtime: r}, nil)
	if e != nil || v["1"] != int64(7) || len(hooks) != 0 {
		t.Fatal(v, e)
	}
	close(release)
	for _, want := range []string{"first", "second"} {
		select {
		case got := <-hooks:
			if got != want {
				t.Fatal(got)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
func TestLockProcess(t *testing.T) {
	ctx := t.Context()
	if path := os.Getenv("GIOR_TEST_LOCK_DB"); path != "" {
		r, e := Open(Options{Database: path})
		if e != nil {
			t.Fatal(e)
		}
		defer r.Close()
		if _, e = r.Turn(ctx, TurnOptions{SessionID: os.Getenv("GIOR_TEST_ID"), Input: Input{Text: "other"}}); !errors.Is(e, ErrBusy) {
			t.Fatal(e)
		}
		return
	}
	path := t.TempDir() + "/main.db"
	r, e := Open(Options{Database: path, Modules: map[string]Module{"test": {"block": func(c CallContext, _ []any) (any, error) { <-c.Context.Done(); return nil, c.Context.Err() }}}, Packages: []Package{pkg("a", `require('gior').instruction('a',require('test').block)`)}})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	o := TurnOptions{Model: "m", Provider: "p", Input: Input{Text: "hi"}}
	a := begin(t, r, o)
	b := begin(t, r, o)
	if e := r.Reload(ctx, ReloadOptions{}); e != ErrBusy {
		t.Fatal(e)
	}
	o.SessionID = a.id
	if _, e = r.Turn(ctx, o); e != ErrBusy {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLockProcess$")
	cmd.Env = append(os.Environ(), "GIOR_TEST_LOCK_DB="+path, "GIOR_TEST_ID="+a.id)
	if data, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(data))
	}
	a.Stop()
	b.Stop()
	drain(t, a)
	drain(t, b)
	if a.Steer(Input{Text: "late"}) != ErrClosed {
		t.Fatal("late steer accepted")
	}
	next := begin(t, r, o)
	next.Stop()
	drain(t, next)
}
func TestUserImages(t *testing.T) {
	var buf bytes.Buffer
	if e := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	good := base64.StdEncoding.EncodeToString(buf.Bytes())
	if _, e := (Input{Images: []string{"bad"}}).record(); e == nil {
		t.Fatal("invalid image")
	}
	rec, e := (Input{Images: []string{good}}).record()
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"chat", "responses", "messages"} {
		if !strings.Contains(encoded(payload(p, Info{}, "", []Record{rec}, true)), good) {
			t.Fatal(p)
		}
	}
}
func TestSharedShutdownBudget(t *testing.T) {
	entered := make(chan bool, 2)
	exited := make(chan bool, 2)
	mod := Module{"block": func(c CallContext, _ []any) (any, error) {
		entered <- true
		<-c.Context.Done()
		exited <- true
		return nil, c.Context.Err()
	}}
	const code = `local g=require('gior');g.on('block',require('test').block);g.on('app.quit',function() end)`
	r, err := Open(Options{Database: ":memory:", Modules: map[string]Module{"test": mod}, Packages: []Package{pkg("one", code), pkg("two", code)}})
	if err != nil {
		t.Fatal(err)
	}
	r.registry.notify(nil, Info{}, Event{Kind: "block"})
	for range 2 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("hook not started")
		}
	}
	start := time.Now()
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 450*time.Millisecond || d > 950*time.Millisecond {
		t.Fatalf("expected one shared grace period, got %s", d)
	}
	for range 2 {
		select {
		case <-exited:
		case <-time.After(time.Second):
			t.Fatal("hook not cancelled")
		}
	}
}
