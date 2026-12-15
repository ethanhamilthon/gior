//go:build live

package giorlib_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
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

	. "github.com/ethanhamilthon/gior/giorlib"
)

func liveSettings(t *testing.T) (Provider, TurnOptions) {
	t.Helper()
	required := func(name string) string {
		t.Helper()
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("missing required environment variable %s", name)
		}
		return value
	}
	p := Provider{
		Name:     required("GIORLIB_E2E_NAME"),
		Protocol: required("GIORLIB_E2E_PROTO"),
		URL:      strings.TrimRight(required("GIORLIB_E2E_BASE"), "/"),
		Key:      required("GIORLIB_E2E_KEY"),
	}
	return p, TurnOptions{Provider: p.Name, Model: required("GIORLIB_E2E_MODEL"), Effort: os.Getenv("GIORLIB_E2E_EFFORT")}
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
	p    Provider
	opts TurnOptions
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
	require(t, errors.Is(turn.Steer(Input{Text: "late"}), ErrClosed), "finished turn accepted steering")
	return s
}

func TestLiveE2E(t *testing.T) {
	f := setup(t)
	ctx := f.ctx
	r := f.open(t)
	check(t, r.SaveProvider(ctx, f.p))
	ps, err := r.Providers(ctx)
	check(t, err)
	require(t, len(ps) == 1 && ps[0] == f.p, "provider round trip failed")
	ids, err := Models(ctx, f.p)
	require(t, err == nil && len(ids) > 0, "provider model discovery failed")
	models, failures, err := r.Models(ctx, f.p.Name)
	check(t, err)
	require(t, len(failures) == 0 && len(models) > 0, "runtime model discovery failed")
	for _, row := range models {
		m := row.(map[string]any)
		require(t, m["provider"] == f.p.Name && slices.Contains(ids, m["id"].(string)), "model catalog mismatch")
	}
	// The model has to see the image: all three possible answers are listed.
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{G: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	check(t, png.Encode(&buf, img))
	o := CompletionOptions{Provider: f.p.Name, Model: f.opts.Model, Effort: f.opts.Effort, System: "Identify the RGB primary color in the image. Answer with only RED, GREEN, or BLUE.", Images: []string{base64.StdEncoding.EncodeToString(buf.Bytes())}}
	answer, u, err := r.Complete(ctx, "What color fills this image?", o)
	check(t, err)
	require(t, strings.TrimSpace(answer) == "GREEN", "wrong RGB primary color")
	require(t, u.Input > 0 && u.Output > 0, "missing vision token usage")
	for _, in := range []Input{{}, {Images: []string{"!"}}, {Images: []string{"YWJj"}}, {Images: []string{strings.Repeat("A", 3<<20)}}} {
		bad := f.opts
		bad.Input = in
		_, err = r.Turn(ctx, bad)
		require(t, err != nil, "invalid input accepted")
	}
	rows, err := r.Sessions(ctx)
	check(t, err)
	require(t, len(rows) == 0, "completion or rejected input created a session")
	data, err := DecodeJSON(`{"items":[true,"abc",42]}`)
	check(t, err)
	check(t, r.SetData(ctx, "persist", data))
	opts := f.opts
	opts.DraftID = r.Draft()
	token := rand.Text()[:10]
	opts.Input.Text = "Remember this code: " + token + ". No tools. Reply only OK."
	turn, err := r.Turn(ctx, opts)
	check(t, err)
	id := turn.SessionID()
	require(t, id == opts.DraftID, "draft ID changed")
	first := finish(t, ctx, r, turn, "OK", 1)
	require(t, len(first.Records) == 2 && first.Records[0].Text == opts.Input.Text, "unexpected initial history")
	_, err = r.Turn(ctx, opts)
	require(t, err != nil, "draft reused")
	check(t, r.Update(ctx, id, Settings{Title: "saved"}))
	check(t, r.Close())
	require(t, errors.Is(r.Reload(ctx, ReloadOptions{}), ErrClosed), "closed runtime accepted reload")
	r = f.open(t)
	rows, err = r.Sessions(ctx)
	check(t, err)
	require(t, len(rows) == 1 && rows[0].ID == id && rows[0].Title == "saved" && rows[0].Model == opts.Model, "lost session settings")
	stored, err := r.Data(ctx, "persist")
	check(t, err)
	require(t, reflect.DeepEqual(stored, data), "lost JSON data")
	keys, err := r.Keys(ctx)
	check(t, err)
	require(t, slices.Equal(keys, []string{"persist"}), "unexpected data keys")
	check(t, r.SetData(ctx, "persist", nil))
	stored, err = r.Data(ctx, "persist")
	check(t, err)
	require(t, stored == nil, "key not deleted")
	resume := TurnOptions{SessionID: id, Input: Input{Text: "No tools. Return only the exact code I asked you to remember."}}
	turn, err = r.Turn(ctx, resume)
	check(t, err)
	second := finish(t, ctx, r, turn, token, 1)
	require(t, len(second.Records) == 5 && reflect.DeepEqual(second.Records[:2], first.Records) && strings.Contains(second.Records[2].Text, "REPL state has been reset") && second.Info.Usage.Input > first.Info.Usage.Input, "resume lost history, reset notice or usage")
	exercisePlugins(t, f, r, id)
	check(t, r.DeleteProvider(ctx, f.p.Name))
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
local g, host = require('gior'), require('probe')
local version = require('lib.version')
g.skill{name='badge', desc='Verification badge', body='verified'}
g.instruction('workflow',function() return 'Use the Lua tool when asked. Run exactly the code provided.' end)
g.fn('verify',function(badge)
  assert(badge=='verified' and g.call.decorate(badge)=='[verified]')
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
		if !errors.Is(r.Reload(c.Context, ReloadOptions{}), ErrBusy) {
			return nil, errors.New("reload while active")
		}
		return code, c.Turn.Steer(Input{Text: follow})
	}
	files := map[string][]byte{"init.lua": []byte(workflow), "lib/version.lua": []byte(`return 'old'`)}
	plugins := ReloadOptions{Modules: map[string]Module{"probe": {"challenge": challenge}}, Packages: []Package{
		{Name: "formatter", Files: map[string][]byte{"init.lua": []byte(`require('gior').fn('decorate',function(x) return '['..x..']' end)`)}},
		{Name: "workflow", Files: files},
	}}
	check(t, r.Initialize(ctx, plugins))
	bad := ReloadOptions{Packages: []Package{{Name: "broken", Files: map[string][]byte{"init.lua": []byte(`error('reject this reload')`)}}}}
	require(t, r.Reload(ctx, bad) != nil, "broken package accepted")
	opts := TurnOptions{SessionID: id, Input: Input{Text: `Run this exact Lua code once, then return just the printed code: saved=verify(skill("badge")); print(saved)`}}
	turn, err := r.Turn(ctx, opts)
	check(t, err)
	s := finish(t, ctx, r, turn, code, 2)
	require(t, len(s.Records) >= 5 && s.Info.Title == "verified", "plugin session update failed")
	tail := s.Records[len(s.Records)-5:]
	require(t, len(tail[1].Calls) == 1 && tail[2].Role == "tool" && tail[2].CallID == tail[1].Calls[0].ID && strings.TrimSpace(tail[2].Text) == code && tail[3].Text == follow, "tool result or steering lost")
	proof, err := peer.Data(ctx, "proof")
	check(t, err)
	require(t, proof == code, "missing plugin write")
	// Reload drains old hook queues. Reading after the barrier avoids sleeps.
	files["lib/version.lua"] = []byte(`return 'new'`)
	check(t, r.Reload(ctx, plugins))
	events, err := peer.Data(ctx, "events")
	check(t, err)
	require(t, events == "turn.started,prompt,step.started,tool.started,tool.finished,step.finished,prompt,step.started,step.finished,turn.finished", "plugin hook order mismatch")
	opts.Input.Text = `Run exactly this Lua code once: print(version()..saved). Reply only with its output.`
	turn, err = r.Turn(ctx, opts)
	check(t, err)
	s = finish(t, ctx, r, turn, "new"+code, 2)
	require(t, strings.TrimSpace(s.Records[len(s.Records)-2].Text) == "new"+code, "reload lost REPL state or reused stale module")
	check(t, r.Reload(ctx, ReloadOptions{}))
	opts.Input.Text = "Reply OK"
	turn, err = r.Turn(ctx, opts)
	check(t, err)
	stopped := false
	for e := range turn.Event() {
		switch e.Kind {
		case "step.started":
			turn.Stop()
		case "turn.finished":
			stopped = e.Text == "stopped"
		}
	}
	require(t, stopped, "turn cancellation failed")
}
