package giorlib

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, proto string, h http.HandlerFunc) (Options, *Agent, <-chan Event) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx := t.Context()
	dir := t.TempDir()
	o := Options{Home: dir, CWD: dir, Provider: "test", Model: "model"}
	if err := SaveProvider(ctx, dir, Provider{"test", proto, srv.URL, ""}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "init.lua"), []byte(`local gior = require("gior"); gior.repl_function('double',function(x) return x*2 end);gior.mentions(function() return {hi='there'} end)`), 0600); err != nil {
		t.Fatal(err)
	}
	a, ch, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return o, a, ch
}
func wait(t *testing.T, ch <-chan Event, kind string) Event {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case e, ok := <-ch:
			if !ok || e.Kind == "error" {
				t.Fatalf("unexpected event %+v", e)
			}
			if e.Kind == kind {
				return e
			}
		case <-timer.C:
			t.Fatal("timeout: ", kind)
		}
	}
}
func tool(w http.ResponseWriter, code string) {
	f := object{"name": "lua", "arguments": encoded(object{"code": code})}
	c := object{"index": 0, "id": "call", "function": f}
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", encoded(object{"choices": []any{object{"delta": object{"tool_calls": []any{c}}}}}))
}
func TestLoop(t *testing.T) {
	var round atomic.Int32
	start := make(chan struct{})
	resume := make(chan struct{})
	o, a, ch := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		switch round.Add(1) {
		case 1:
			close(start)
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
			tool(w, `x=double(21);write('test','abc');edit('test','b','d');print(x,read('test'))`)
		case 2:
			if !strings.Contains(encoded(body), "steer") {
				t.Error("missing steer")
			}
			tool(w, `print(x+1)`)
		default:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
		}
	})
	ctx := t.Context()
	p, err := a.Mentions(ctx)
	if err != nil || p["hi"] != "there" {
		t.Fatal(p, err)
	}
	if err = a.Prompt(ctx, "start"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-start:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	if err = a.Prompt(ctx, "steer"); err != nil {
		t.Fatal(err)
	}
	close(resume)
	if v := wait(t, ch, "tool.finished").Text; v != "42\tadc\n" {
		t.Fatal(v)
	}
	if v := wait(t, ch, "tool.finished").Text; v != "43\n" {
		t.Fatal(v)
	}
	wait(t, ch, "turn.finished")
	a.Close()
	o.ID = a.Info().ID
	b, _, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s, err := GetSession(ctx, o.Home, o.ID)
	if err != nil || len(s.Records) != 7 {
		t.Fatal(s, err)
	}
}
func TestStop(t *testing.T) {
	for _, code := range []string{`while true do end`, `sh('sleep 20')`} {
		t.Run(code, func(t *testing.T) {
			_, a, ch := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) { tool(w, code) })
			if err := a.Prompt(t.Context(), "test"); err != nil {
				t.Fatal(err)
			}
			wait(t, ch, "tool.started")
			time.Sleep(30 * time.Millisecond)
			a.Stop()
			if v := wait(t, ch, "turn.finished").Text; v != "stopped" {
				t.Fatal(v)
			}
		})
	}
}
func TestProtocols(t *testing.T) {
	for proto, data := range map[string]string{"messages": `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}

data: {"type":"message_stop"}

`, "responses": `data: {"type":"response.output_text.delta","delta":"ok"}

data: {"type":"response.completed"}

`} {
		t.Run(proto, func(t *testing.T) {
			_, a, ch := fixture(t, proto, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, data) })
			if err := a.Prompt(context.Background(), "hi"); err != nil {
				t.Fatal(err)
			}
			if wait(t, ch, "text.delta").Text != "ok" {
				t.Fatal("wrong text")
			}
			wait(t, ch, "turn.finished")
		})
	}
}
func TestCloseUndrained(t *testing.T) {
	_, a, _ := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		for range 512 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
		}
	})
	if err := a.Prompt(t.Context(), "test"); err != nil {
		t.Fatal(err)
	}
	limit := time.After(3 * time.Second)
	for len(a.events) < cap(a.events) {
		select {
		case <-limit:
			t.Fatal("did not fill channel")
		case <-time.After(time.Millisecond):
		}
	}
	a.Close()
}
func TestStopHTTP(t *testing.T) {
	started := make(chan struct{})
	_, a, ch := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		var data object
		json.NewDecoder(r.Body).Decode(&data)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	if err := a.Prompt(t.Context(), "test"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no request")
	}
	a.Stop()
	if v := wait(t, ch, "turn.finished").Text; v != "stopped" {
		t.Fatal(v)
	}
}
func TestOfficialPlugins(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("../plugins")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(root, filepath.Join(dir, "plugins")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("official plugin check"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("REX_BLOCK", "")
	t.Setenv("HOME", dir)
	a, _, err := Start(t.Context(), Options{Home: dir, CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !strings.Contains(a.tools.system, "official plugin check") {
		t.Fatal("missing project rules")
	}
	if _, err = a.Mentions(t.Context()); err != nil {
		t.Fatal(err)
	}
}
func TestProtocolRoundTrip(t *testing.T) {
	for _, proto := range []string{"chat", "messages", "responses"} {
		t.Run(proto, func(t *testing.T) {
			var requests atomic.Int32
			_, a, events := fixture(t, proto, func(w http.ResponseWriter, r *http.Request) {
				var body object
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				send := func(v object) { fmt.Fprintf(w, "data: %s\n\n", encoded(v)) }
				const code = `print(6*7)`
				args := encoded(object{"code": code})
				if requests.Add(1) == 1 {
					switch proto {
					case "chat":
						tool(w, code)
					case "responses":
						send(object{"type": "response.output_item.done", "item": object{"type": "function_call", "call_id": "call", "name": "lua", "arguments": args}})
						send(object{"type": "response.completed"})
					case "messages":
						send(object{"type": "content_block_start", "content_block": object{"type": "tool_use", "name": "lua", "id": "call", "input": object{}}})
						for _, part := range []string{args[:5], args[5:]} {
							send(object{"type": "content_block_delta", "delta": object{"type": "input_json_delta", "partial_json": part}})
						}
						send(object{"type": "content_block_stop"})
						send(object{"type": "message_stop"})
					}
					return
				}
				key := map[string]string{"chat": "tool_call_id", "messages": "tool_result", "responses": "function_call_output"}[proto]
				if !strings.Contains(encoded(body), key) || !strings.Contains(encoded(body), `42\n`) {
					t.Errorf("missing tool result for %s", proto)
				}
				switch proto {
				case "chat":
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
				case "messages":
					send(object{"type": "content_block_delta", "delta": object{"type": "text_delta", "text": "ok"}})
					send(object{"type": "message_stop"})
				case "responses":
					send(object{"type": "response.output_text.delta", "delta": "ok"})
					send(object{"type": "response.completed"})
				}
			})
			if err := a.Prompt(t.Context(), "test"); err != nil {
				t.Fatal(err)
			}
			if v := wait(t, events, "tool.finished").Text; v != "42\n" {
				t.Fatal(v)
			}
			if v := wait(t, events, "text.delta").Text; v != "ok" {
				t.Fatal(v)
			}
			wait(t, events, "turn.finished")
			if requests.Load() != 2 {
				t.Fatal(requests.Load())
			}
		})
	}
}
