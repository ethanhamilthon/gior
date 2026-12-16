//go:build live

package giorlib

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/ethanhamilthon/gior/giorlib/internal/lua"
	"github.com/ethanhamilthon/gior/internal/jsonvalue"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func liveSettings(t *testing.T) (provider, Info) {
	t.Helper()
	required := func(name string) string {
		t.Helper()
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("missing required environment variable %s", name)
		}
		return value
	}
	p := provider{
		Name:     required("GIORLIB_E2E_NAME"),
		Protocol: required("GIORLIB_E2E_PROTO"),
		URL:      strings.TrimRight(required("GIORLIB_E2E_BASE"), "/"),
		Key:      required("GIORLIB_E2E_KEY"),
	}
	return p, Info{Provider: p.Name, Model: required("GIORLIB_E2E_MODEL"), Effort: os.Getenv("GIORLIB_E2E_EFFORT")}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func require(t *testing.T, ok bool, message string) {
	t.Helper()
	if !ok {
		t.Fatal(message)
	}
}

type fixture struct {
	ctx  context.Context
	db   string
	p    provider
	opts Info
}

func setup(t *testing.T) fixture {
	t.Helper()
	p, opts := liveSettings(t)
	home := t.TempDir()
	t.Setenv("GIOR_HOME", home)
	opts.CWD = t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	t.Cleanup(cancel)
	return fixture{ctx, filepath.Join(home, "main.db"), p, opts}
}

func (f fixture) open(t *testing.T) *Runtime {
	t.Helper()
	r, err := Open(Options{Database: f.db, Diagnostic: func(error) { t.Error("unexpected Lua diagnostic") }})
	check(t, err)
	t.Cleanup(func() { check(t, r.Close()) })
	return r
}

// Verify the public event stream against the committed database, not just the final text.
func finish(t *testing.T, ctx context.Context, r *Runtime, turn *Turn, want string, steps int) Snapshot {
	t.Helper()
	var id string
	var status string
	var text, arguments, output strings.Builder
	var usage Usage
	var started, finished, tools int
	for e := range turn.Event() {
		if id == "" {
			require(t, e.Kind == "turn.started" && e.TurnID != "", "missing turn.started")
			id = e.TurnID
		}
		require(t, status == "" && e.SessionID == turn.SessionID() && e.TurnID == id, "event outside turn")
		switch e.Kind {
		case "step.started":
			require(t, started == finished, "overlapping steps")
			started++
			text.Reset()
		case "text.delta":
			require(t, started == finished+1, "text outside step")
			text.WriteString(e.Text)
		case "stream.reset":
			arguments.Reset()
		case "tool.delta":
			require(t, started == finished+1 && tools == 0, "argument delta outside generation")
			arguments.WriteString(e.Text)
		case "tool.started":
			require(t, arguments.Len() > 0 && arguments.String() == e.Text, "streamed arguments differ from tool call")
			arguments.Reset()
			output.Reset()
			tools++
		case "tool.output.delta":
			require(t, tools == 1, "output outside execution")
			output.WriteString(e.Text)
		case "tool.finished":
			require(t, output.Len() > 0 && output.String() == e.Text, "streamed print output differs from result")
			tools--
			require(t, tools == 0, "unpaired tool events")
		case "step.finished":
			finished++
			require(t, finished == started && tools == 0 && e.Usage != nil, "unfinished step")
			u := *e.Usage
			require(t, u.Input > usage.Input && u.Output > usage.Output && u.Context > 0, "missing cumulative usage")
			usage = u
		case "turn.finished":
			status = e.Text
			require(t, e.Usage != nil && *e.Usage == usage, "final usage differs from step usage")
		}
	}
	if status != "completed" || started != steps || finished != steps {
		t.Fatalf("status %q, steps %d/%d, expected %d; context: %v", status, finished, started, steps, ctx.Err())
	}
	s, err := r.Session(ctx, turn.SessionID())
	check(t, err)
	require(t, !s.Info.Active && s.Info.Usage == usage, "session lock or usage mismatch")
	require(t, len(s.Records) > 0, "missing history")
	last := s.Records[len(s.Records)-1]
	require(t, last.Role == "assistant" && last.Text == text.String() && strings.TrimSpace(last.Text) == want, "stream and saved response must both match expected text")
	_, err = turn.Steer(Input{Text: "late"})
	require(t, errors.Is(err, ErrClosed), "finished turn accepted steering")
	return s
}

// Pattern matching runs in C without VM instructions, so cancellation must reach it directly.
func checkPatterns(t *testing.T) {
	t.Helper()
	vm := lua.New()
	defer vm.Close()
	got, err := vm.Run(t.Context(), `local s='key: a1, b22; x=[c333]'
local w={} for k in s:gmatch('%a%d+') do w[#w+1]=k end
local r,n=string.gsub(s,'(%a)(%d+)','%2%1')
local function all(...) return table.concat(table.pack(...),':') end
return table.concat({all(s:find('b22',1,true)), all(s:find('(%a)(%d)')), string.match(s,'%[(.-)%]'), table.concat(w,'|'), r, n, all(('abc'):gsub('',{})), s:match('()x')},',')`)
	check(t, err)
	require(t, got == "10:12,6:7:a:1,c333,a1|b22|c333,key: 1a, 22b; x=[333c],3,abc:4,15", fmt.Sprintf("pattern semantics changed: %v", got))
	_, err = vm.Run(t.Context(), `return ('x'):rep(300):find(('x?'):rep(300)..('x'):rep(300))`)
	require(t, err != nil && strings.Contains(err.Error(), "pattern too complex"), "recursion limit lost")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = vm.Run(ctx, `local s=('a'):rep(3000)
return coroutine.wrap(function() return s:match(('.?'):rep(50)..'keyword%-generator.-/') end)()`)
	require(t, err != nil && strings.Contains(err.Error(), "interrupted") && time.Since(start) < 5*time.Second, fmt.Sprintf("backtracking pattern was not interrupted: %v after %v", err, time.Since(start)))
	got, err = vm.Run(t.Context(), `return ('ok'):match('o(.)')`)
	require(t, err == nil && got == "k", "VM unusable after interrupted match")
}

func TestLiveE2E(t *testing.T) {
	checkPatterns(t)
	f := setup(t)
	ctx := f.ctx
	r := f.open(t)
	f.p.Headers = map[string]string{"X-Title": "Gior"}
	f.p.Models = map[string]object{f.opts.Model: {"name": "Live model"}}
	// Messages-compatible gateways need not expose a model catalog.
	if f.p.Protocol == "messages" {
		discover := false
		f.p.Discover = &discover
	}
	check(t, r.saveProvider(ctx, f.p))
	ps, err := r.providers(ctx)
	check(t, err)
	require(t, len(ps) == 1 && reflect.DeepEqual(ps[0], f.p), "provider round trip failed")
	ids := []string{f.opts.Model}
	if f.p.Discover == nil {
		remote, err := discover(ctx, f.p)
		check(t, err)
		require(t, len(remote) > 0, "empty provider catalog")
		ids = append(ids, remote...)
	}
	models, failures, err := r.models(ctx, f.p.Name)
	check(t, err)
	require(t, len(failures) == 0 && len(models) > 0, "runtime model discovery failed")
	matches := 0
	for _, row := range models {
		m := row.(map[string]any)
		require(t, m["provider"] == f.p.Name && slices.Contains(ids, m["id"].(string)), "model catalog mismatch")
		if m["id"] == f.opts.Model {
			matches++
			require(t, m["name"] == "Live model", "missing model metadata")
		}
	}
	require(t, matches == 1, "expected one merged model")
	// The model has to see the image: all three possible answers are listed.
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{G: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	check(t, png.Encode(&buf, img))
	o := completionOptions{Provider: f.p.Name, Model: f.opts.Model, Effort: f.opts.Effort, System: "Identify the RGB primary color in the image. Answer with only RED, GREEN, or BLUE.", Images: []string{base64.StdEncoding.EncodeToString(buf.Bytes())}}
	answer, u, err := r.complete(ctx, "What color fills this image?", o)
	check(t, err)
	require(t, strings.TrimSpace(answer) == "GREEN", "wrong RGB primary color")
	require(t, u.Input > 0 && u.Output > 0, "missing vision token usage")
	for _, in := range []Input{{}, {Images: []string{"!"}}, {Images: []string{"YWJj"}}, {Images: []string{strings.Repeat("A", 3<<20)}}} {
		bad := TurnOptions{SessionID: r.Draft(f.opts)}
		bad.Input = in
		_, err = r.Turn(ctx, bad)
		require(t, err != nil, "invalid input accepted")
	}
	rows, err := r.Sessions(ctx)
	check(t, err)
	require(t, len(rows) == 0, "completion or rejected input created a session")
	data, err := jsonvalue.Decode(`{"items":[true,"abc",42]}`)
	check(t, err)
	check(t, r.setData(ctx, "persist", data))
	opts := TurnOptions{SessionID: r.Draft(f.opts)}
	token := rand.Text()[:10]
	opts.Input.Text = "Remember this code: " + token + ". No tools. Reply only OK."
	turn, err := r.Turn(ctx, opts)
	check(t, err)
	id := turn.SessionID()
	require(t, id == opts.SessionID, "draft ID changed")
	first := finish(t, ctx, r, turn, "OK", 1)
	require(t, len(first.Records) == 2 && first.Records[0].Text == opts.Input.Text, "unexpected initial history")
	check(t, r.update(ctx, id, settings{Title: "saved"}, ""))
	check(t, r.Close())
	require(t, errors.Is(r.Unload(), ErrClosed), "closed runtime accepted reload")
	r = f.open(t)
	ps, err = r.providers(ctx)
	check(t, err)
	require(t, len(ps) == 1 && reflect.DeepEqual(ps[0], f.p), "lost provider settings after reopen")
	rows, err = r.Sessions(ctx)
	check(t, err)
	require(t, len(rows) == 1 && rows[0].ID == id && rows[0].Title == "saved" && rows[0].Model == f.opts.Model, "lost session settings")
	stored, err := r.data(ctx, "persist")
	check(t, err)
	require(t, reflect.DeepEqual(stored, data), "lost JSON data")
	keys, err := r.keys(ctx)
	check(t, err)
	require(t, slices.Equal(keys, []string{"persist"}), "unexpected data keys")
	check(t, r.setData(ctx, "persist", nil))
	stored, err = r.data(ctx, "persist")
	check(t, err)
	require(t, stored == nil, "key not deleted")
	resume := TurnOptions{SessionID: id, Input: Input{Text: "No tools. Return only the exact code I asked you to remember."}}
	turn, err = r.Turn(ctx, resume)
	check(t, err)
	second := finish(t, ctx, r, turn, token, 1)
	require(t, len(second.Records) == 5 && reflect.DeepEqual(second.Records[:2], first.Records) && strings.Contains(second.Records[2].Text, "REPL state has been reset") && second.Info.Usage.Input > first.Info.Usage.Input, "resume lost history, reset notice or usage")
	exercisePlugins(t, f, r, id)
	current, err := r.Session(ctx, id)
	check(t, err)
	check(t, r.deleteProvider(ctx, current.Info.Provider))
	turn, err = r.Turn(ctx, resume)
	check(t, err)
	var failed, reported bool
	for e := range turn.Event() {
		switch e.Kind {
		case "error":
			reported = true
		case "turn.finished":
			failed = e.Text == "failed"
		}
	}
	require(t, failed && reported, "missing provider did not fail turn")
}

// Both packages run in the same runtime as the resumed session. The only Go
// bridge supplies a fresh challenge and steers while the Lua call is suspended.
const workflow = `
local g, host = require('gior'), require('client')
local version = require('lib.version')
g.fn('badge',function() return 'verified' end)
g.instruction('workflow',function() return 'Use the Lua tool when asked. Run exactly the code provided.' end)
g.fn('verify',function(badge)
  assert(badge=='verified' and require('formatter').decorate(badge)=='[verified]')
  local s=g.session.get()
  assert(s.active and g.session.list()[1].id==s.id)
  g.session.update{title='verified'}
  local ps=g.provider.list()
  assert(#ps==1 and ps[1].key==nil)
  local copy=s.provider..'-copy'
  g.provider.create{name=copy,protocol=ps[1].protocol,url=ps[1].url}
  g.provider.update{name=copy,url='https://example.invalid'}
  local found=false
  for _,p in ipairs(g.provider.list()) do
    if p.name==copy then found=p.url=='https://example.invalid' end
  end
  assert(found)
  g.provider.delete(copy)
  assert(#g.provider.list()==1)
  local models,errs=g.models(s.provider)
  assert(#models>0 and not next(errs))
  local text,u=g.llm{prompt='Reply only YES.'}
  assert(text:match('^%s*YES%s*$') and u.input>0 and u.output>0)
  local code=host.challenge(s.id)
  g.data.update('proof',code)
  assert(g.data.get('proof')==code and g.data.list()[1]=='proof')
  return code
end)
g.fn('version',function() return version end)
g.command(function() g.session.update{title='command-'..version} end,{ns='test',name='mark',desc='Mark session'})
local events={}
for _,name in ipairs({'turn.started','prompt','step.started','tool.started','tool.finished','step.finished','turn.finished'}) do
  g.on(name,function(e)
    assert(e.session_id==e.session.id and e.turn_id~='')
    events[#events+1]=e.kind
    if e.kind=='turn.finished' then g.data.update('events',table.concat(events,',')) end
  end)
end
`

func exercisePlugins(t *testing.T, f fixture, r *Runtime, id string) {
	t.Helper()
	ctx := f.ctx
	peer := f.open(t)
	code := rand.Text()[:10]
	follow := "Now reply only with the exact code printed by the tool."
	// Reuse the three tool turns instead of paying for three full suites.
	chat, messages := f.p, f.p
	if base := os.Getenv("GIORLIB_E2E_MESSAGES_BASE"); base != "" {
		chat.Name, chat.Protocol = f.p.Name+"-chat", "chat"
		messages.Name, messages.Protocol = f.p.Name+"-messages", "messages"
		messages.URL = strings.TrimRight(base, "/")
	}
	challenge := func(c CallContext, args []any) (any, error) {
		if c.Package != "workflow" || c.Runtime != r || c.Turn == nil || c.Session == nil || c.Session.ID != id || len(args) != 1 || args[0] != id {
			return nil, errors.New("wrong call context")
		}
		for _, other := range []*Runtime{r, peer} {
			_, err := other.Turn(c.Context, TurnOptions{SessionID: id, Input: Input{Text: "locked"}})
			if !errors.Is(err, ErrBusy) {
				return nil, errors.New("session lock not enforced")
			}
		}
		if !errors.Is(r.Unload(), ErrBusy) {
			return nil, errors.New("reload while active")
		}
		if err := r.saveProvider(c.Context, chat); err != nil {
			return nil, err
		}
		if err := r.update(c.Context, id, settings{Provider: chat.Name, Model: f.opts.Model, Effort: f.opts.Effort}, ""); err != nil {
			return nil, err
		}
		_, steerErr := c.Turn.Steer(Input{Text: follow})
		return code, steerErr
	}
	r.client = Module{"challenge": challenge}
	files := map[string]string{"init": workflow, "lib.version": `return 'old'`}
	loadPlugins := func() {
		check(t, r.Load(ctx, "formatter", map[string]string{"init": `return {decorate=function(x) return '['..x..']' end}`}))
		check(t, r.Load(ctx, "workflow", files))
	}
	loadPlugins()
	require(t, r.Load(ctx, "broken", map[string]string{"init": `error('reject')`}) != nil, "broken package accepted")
	check(t, r.Load(ctx, "limits", map[string]string{"init": `local g=require('gior')
assert(g.settings().output_size==8192 and g.settings{output_size=4096}.output_size==4096)
assert(not pcall(g.settings,{output_size=0}) and not pcall(g.settings,{unknown=1}))`}))
	require(t, r.registry.outputLimit() == 4096 && strings.Contains(luaDescription(4096), "capped at 4 KB"), "output_size setting ignored")
	big := strings.Repeat("я", 5000)
	clipped := clip(big, 4096)
	require(t, len(clipped) <= 4096 && utf8.ValidString(clipped) && strings.HasPrefix(clipped, "я") && strings.HasSuffix(clipped, "я") && strings.Contains(clipped, "[truncated ") && clip("short", 4096) == "short", "tool output not clipped in the middle")
	opts := TurnOptions{SessionID: id, Input: Input{Text: `Run this exact Lua code once, then return just the printed code: saved=verify(badge()); print(saved)`}}
	turn, err := r.Turn(ctx, opts)
	check(t, err)
	s := finish(t, ctx, r, turn, code, 2)
	require(t, len(s.Records) >= 5 && s.Info.Title == "verified", "plugin session update failed")
	tail := s.Records[len(s.Records)-5:]
	require(t, len(tail[1].Calls) == 1 && tail[2].Role == "tool" && tail[2].CallID == tail[1].Calls[0].ID && strings.TrimSpace(tail[2].Text) == code && tail[3].Text == follow, "tool result or steering lost")
	require(t, tail[1].Source == f.p.Protocol && tail[4].Source == f.p.Protocol && s.Info.Provider == chat.Name, "provider change must wait for the next turn")
	original := tail[2]
	require(t, original.ID != "" && !original.Dropped, "missing tool output ID")
	cmds := r.Commands()
	require(t, len(cmds) == 1, "missing workflow command")
	check(t, cmds[0].Run(id).Wait())
	marked, err := peer.Session(ctx, id)
	check(t, err)
	require(t, marked.Info.Title == "command-old" && reflect.DeepEqual(marked.Records, s.Records), "command did not preserve history")
	proof, err := peer.data(ctx, "proof")
	check(t, err)
	require(t, proof == code, "missing plugin write")
	// Reload drains old hook queues. Reading after the barrier avoids sleeps.
	files["lib.version"] = `return 'new'`
	check(t, r.Unload())
	require(t, r.registry.outputLimit() == DefaultOutputSize, "settings survived reload")
	loadPlugins()
	events, err := peer.data(ctx, "events")
	check(t, err)
	require(t, events == "turn.started,prompt,step.started,tool.started,tool.finished,step.finished,prompt,step.started,step.finished,turn.finished", "plugin hook order mismatch")
	require(t, errors.Is(cmds[0].Run(id).Wait(), ErrClosed), "stale command survived reload")
	opts.Input.Text = fmt.Sprintf(`Run exactly this Lua code once and reply only with its output:
-- The verification code is retained in saved.
drop(%q); print(version()..saved)`, original.ID)
	turn, err = r.Turn(ctx, opts)
	check(t, err)
	s = finish(t, ctx, r, turn, "new"+code, 2)
	require(t, strings.TrimSpace(s.Records[len(s.Records)-2].Text) == "new"+code, "reload lost REPL state or reused stale module")
	checkSource := func(s Snapshot, p provider) {
		t.Helper()
		n := len(s.Records)
		require(t, s.Info.Provider == p.Name && n >= 3 && s.Records[n-3].Source == p.Protocol && s.Records[n-1].Source == p.Protocol, "wrong tool or final response protocol: expected "+p.Protocol)
	}
	checkSource(s, chat)
	index := len(marked.Records) - 3
	dropped := s.Records[index]
	require(t, dropped.ID == original.ID && dropped.Dropped && dropped.Text == original.Text, "drop lost tool data")
	require(t, strings.Contains(encoded(payload(chat.Protocol, s.Info, "", s.Records, luaDescription(DefaultOutputSize))), "[dropped, use recover("), "missing drop marker")
	check(t, r.saveProvider(ctx, messages))
	check(t, r.update(ctx, id, settings{Provider: messages.Name, Model: f.opts.Model, Effort: f.opts.Effort}, ""))
	opts.Input.Text = fmt.Sprintf(`Run exactly this Lua code once and reply only with its output: recover(%q); print(saved)`, original.ID)
	turn, err = r.Turn(ctx, opts)
	check(t, err)
	s = finish(t, ctx, r, turn, code, 2)
	checkSource(s, messages)
	require(t, reflect.DeepEqual(s.Records[index], original), "recover did not restore original tool output")
	change, err := r.Drop(ctx, id, original.ID)
	check(t, err)
	require(t, change == ContextChange{Outputs: 1}, "runtime drop not counted")
	s, err = peer.Session(ctx, id)
	check(t, err)
	require(t, s.Records[index].Dropped && s.Records[index].Text == original.Text, "runtime drop lost tool data")
	change, err = r.Drop(ctx, id, original.ID)
	check(t, err)
	require(t, change == ContextChange{}, "repeated runtime drop counted")
	_, err = r.Drop(ctx, id, "missing")
	require(t, err != nil, "runtime drop accepted unknown ID")
	_, err = r.Drop(ctx, newID(), original.ID)
	require(t, err != nil, "runtime drop accepted unknown session")
	_, err = r.DropImages(ctx, id, -1)
	require(t, err != nil, "negative keep accepted")
	shot := Record{Role: "user", Images: []Image{{MIME: "image/png", Data: "a"}, {MIME: "image/png", Data: "b"}, {MIME: "image/png", Data: "c"}}}
	_, err = r.db.Exec("INSERT INTO history(session,data) VALUES(?,?)", id, encoded(shot))
	check(t, err)
	change, err = r.DropImages(ctx, id, 1)
	check(t, err)
	require(t, change == ContextChange{Images: 2}, "drop images keep count mismatch")
	s, err = peer.Session(ctx, id)
	check(t, err)
	imgs := s.Records[len(s.Records)-1].Images
	require(t, imgs[0].Dropped && imgs[1].Dropped && !imgs[2].Dropped && imgs[2].ID != "" && imgs[0].Data == "a", "drop images kept the wrong image")
	for _, p := range []string{"chat", "responses", "messages"} {
		body := encoded(payload(p, s.Info, "", s.Records, luaDescription(DefaultOutputSize)))
		require(t, strings.Count(body, "[image, 1 B; drop_images") == 1 && strings.Count(body, "[image dropped") == 2 && strings.Contains(body, `to drop this output, `), "missing size labels for "+p)
	}
	require(t, humanSize(42<<10) == "42 KB" && humanSize(3<<19) == "1.5 MB", "size label format")
	change, err = r.DropImages(ctx, id, 0)
	check(t, err)
	require(t, change == ContextChange{Images: 1}, "drop all images mismatch")
	s, err = peer.Session(ctx, id)
	check(t, err)
	require(t, strings.Count(encoded(payload(messages.Protocol, s.Info, "", s.Records, luaDescription(DefaultOutputSize))), "[image dropped") == 3, "missing image drop markers")
	check(t, r.Unload())
	opts.Input.Text = "Reply OK"
	turn, err = r.Turn(ctx, opts)
	check(t, err)
	stopped := false
	for e := range turn.Event() {
		switch e.Kind {
		case "step.started":
			_, busy := r.Drop(ctx, id, original.ID)
			require(t, errors.Is(busy, ErrBusy), "runtime drop ignored active turn")
			turn.Stop()
		case "turn.finished":
			stopped = e.Text == "stopped"
		}
	}
	require(t, stopped, "turn cancellation failed")
}
