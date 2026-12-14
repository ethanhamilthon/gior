package giorlib

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, proto string, h http.HandlerFunc) (*Runtime, TurnOptions) {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	r, e := Open(Options{Database: ":memory:"})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { r.Close() })
	if e = r.SaveProvider(t.Context(), Provider{"test", proto, s.URL, ""}); e != nil {
		t.Fatal(e)
	}
	return r, TurnOptions{CWD: t.TempDir(), Provider: "test", Model: "model", Input: Input{Text: "test"}}
}
func begin(t *testing.T, r *Runtime, o TurnOptions) *Turn {
	t.Helper()
	a, e := r.Turn(t.Context(), o)
	if e != nil {
		t.Fatal(e)
	}
	return a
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
func TestStop(t *testing.T) {
	for _, code := range []string{`while true do end`, `for i=1,1e12 do end`} {
		t.Run(code, func(t *testing.T) {
			rt, o := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) { tool(w, code) })
			a := begin(t, rt, o)
			ch := a.Event()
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
			rt, o := fixture(t, proto, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, data) })
			ch := begin(t, rt, o).Event()
			if wait(t, ch, "text.delta").Text != "ok" {
				t.Fatal("wrong text")
			}
			wait(t, ch, "turn.finished")
		})
	}
}
func TestCloseUndrained(t *testing.T) {
	rt, o := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		for range 512 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
		}
	})
	a := begin(t, rt, o)
	limit := time.After(3 * time.Second)
	for len(a.events) < cap(a.events) {
		select {
		case <-limit:
			t.Fatal("did not fill channel")
		case <-time.After(time.Millisecond):
		}
	}
	rt.Close()
}
func TestStopHTTP(t *testing.T) {
	started := make(chan struct{})
	rt, o := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		var data object
		json.NewDecoder(r.Body).Decode(&data)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	a := begin(t, rt, o)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no request")
	}
	a.Stop()
	if v := wait(t, a.Event(), "turn.finished").Text; v != "stopped" {
		t.Fatal(v)
	}
}
func TestProtocolRoundTrip(t *testing.T) {
	for _, proto := range []string{"chat", "messages", "responses"} {
		t.Run(proto, func(t *testing.T) {
			var requests atomic.Int32
			rt, o := fixture(t, proto, func(w http.ResponseWriter, r *http.Request) {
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
			a := begin(t, rt, o)
			ch := a.Event()
			if v := wait(t, ch, "tool.finished").Text; v != "42\n" {
				t.Fatal(v)
			}
			if v := wait(t, ch, "text.delta").Text; v != "ok" {
				t.Fatal(v)
			}
			wait(t, ch, "turn.finished")
			if requests.Load() != 2 {
				t.Fatal(requests.Load())
			}
		})
	}
}
