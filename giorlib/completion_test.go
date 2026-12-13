package giorlib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompleteProtocols(t *testing.T) {
	for proto, data := range map[string]string{
		"chat": `{"choices":[{"delta":{"reasoning_content":"secret","content":" A"}}]}
{"choices":[{"delta":{"content":"B "},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":9}}}`,
		"messages": `{"type":"message_start","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":9}}}
{"type":"content_block_start","content_block":{"type":"thinking"}}
{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"secret"}}
{"type":"content_block_stop"}
{"type":"content_block_start","content_block":{"type":"text","text":" A"}}
{"type":"content_block_delta","delta":{"type":"text_delta","text":"B "}}
{"type":"message_delta","usage":{"output_tokens":3}}
{"type":"message_stop"}`,
		"responses": `{"type":"response.reasoning_summary_text.delta","delta":"secret"}
{"type":"response.output_text.delta","delta":" A"}
{"type":"response.output_text.delta","delta":"B "}
{"type":"response.completed","response":{"usage":{"input_tokens":10,"output_tokens":3,"input_tokens_details":{"cached_tokens":9}}}}`,
	} {
		t.Run(proto, func(t *testing.T) {
			ctx, home := t.Context(), t.TempDir()
			requests := make(chan object, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body object
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if r.Header.Get("Authorization") != "Bearer key" && r.Header.Get("x-api-key") != "key" {
					t.Error("missing auth")
				}
				requests <- body
				fmt.Fprintln(w, data)
			}))
			defer srv.Close()
			if err := SaveProvider(ctx, home, Provider{"p", proto, srv.URL, "key"}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(encoded(payload(proto, Info{}, "agent", nil, true)["tools"]), `"lua"`) {
				t.Fatal("missing agent tools")
			}
			for _, custom := range []bool{true, false} {
				o := CompletionOptions{Home: home, Provider: "p", Model: "m", Effort: "none"}
				if custom {
					o.System = "sys"
					o.Effort = "high"
				}
				text, u, err := Complete(ctx, "question", o)
				if err != nil || text != " AB " || u != (Usage{Input: 10, Output: 3, Cached: 9, CacheBase: 10}) {
					t.Fatal(text, u, err)
				}
				body := <-requests
				msgs := items(body["messages"])
				system := body["system"]
				effort := body["reasoning_effort"]
				switch proto {
				case "responses":
					msgs = items(body["input"])
					system = body["instructions"]
					effort = obj(body["reasoning"])["effort"]
				case "messages":
					effort = obj(body["output_config"])["effort"]
					if custom != (body["thinking"] != nil) {
						t.Error(body)
					}
				case "chat":
					if custom {
						system = obj(msgs[0])["content"]
						msgs = msgs[1:]
					}
				}
				if custom && (system != "sys" || effort != "high") || !custom && (system != nil || effort != nil) {
					t.Error(body)
				}
				if _, ok := body["tools"]; ok || body["model"] != "m" || len(msgs) != 1 || obj(msgs[0])["role"] != "user" || !strings.Contains(encoded(msgs), `"question"`) {
					t.Error(body)
				}
			}
			if sessions, err := ListSessions(ctx, home); err != nil || len(sessions) != 0 {
				t.Fatal(sessions, err)
			}
		})
	}
}
func TestCompleteErrors(t *testing.T) {
	home := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		switch body["model"] {
		case "fail":
			http.Error(w, "token-SECRET", 401)
		case "tool":
			tool(w, "return 1")
		case "cancel":
			fmt.Fprintln(w, `{"choices":[{"delta":{"content":"partial"}}]}`)
			w.(http.Flusher).Flush()
			cancel()
			<-r.Context().Done()
		default:
			t.Error(body)
		}
	}))
	defer srv.Close()
	if err := SaveProvider(ctx, home, Provider{"p", "chat", srv.URL, "token-SECRET"}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"", "unknown", "fail", "tool", "cancel"} {
		o := CompletionOptions{Home: home, Provider: "p", Model: m}
		if m == "unknown" {
			o.Provider = m
		}
		text, _, err := Complete(ctx, "q", o)
		if err == nil || text != "" || strings.Contains(err.Error(), "SECRET") || m == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatal(m, text, err)
		}
	}
}

func TestPluginComplete(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	var turns atomic.Int32
	requests := make(chan object, 12)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		if body["tools"] != nil {
			if turns.Add(1) == 1 {
				tool(w, `assert(llm==nil and providers==nil and not pcall(_host,'providers'));print(ask())`)
				return
			}
			fmt.Fprintln(w, `{"choices":[{"message":{"content":"final"}}],"usage":{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":0}}}`)
			return
		}
		if body["model"] == "fail" {
			http.Error(w, "SECRET", 400)
			return
		}
		body["path"] = r.URL.Path
		requests <- body
		fmt.Fprintln(w, `{"choices":[{"message":{"content":"private"}}],"usage":{"prompt_tokens":500}}`)
	}))
	defer srv.Close()
	o := Options{Home: home, Provider: "z", Model: "original", Effort: "low", Lua: `
 local g=require('gior')
 assert(#g.providers()==0)
 g.system('plugin-secret')
 g.mentions(function()
 local ps=g.providers();assert(#ps==2 and ps[1].name=='a' and ps[2].name=='z')
 for _,p in ipairs(ps) do assert(p.protocol=='chat' and p.url and not p.key and not p.Key) end
 assert(not pcall(g.llm,'q',{provider='a'}))
 assert(not pcall(g.llm,'q',{model=123}))
 assert(not pcall(g.llm,'q',{home='/'}))
 local ok,err=pcall(g.llm,'q',{model='fail'});assert(not ok and not tostring(err):find('SECRET'))
 for _,opts in ipairs({{}, {provider='z'}, {model='x'}, {provider='a',model='y'}, {effort='none'}, {effort='high',system='sys'}}) do assert(g.llm('q',opts)=='private') end
 return {ok='yes'} end)
 g.repl_function('ask',function() return g.llm('q') end)`}
	a, ch, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	wait(t, ch, "session.started")
	for _, name := range []string{"z", "a"} {
		if err := SaveProvider(ctx, home, Provider{name, "chat", srv.URL + "/" + name, "SECRET"}); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := a.Mentions(ctx); err != nil || result["ok"] != "yes" {
		t.Fatal(result, err)
	}
	if len(requests) != 6 || len(ch) != 0 {
		t.Fatal(len(requests), len(ch))
	}
	check := func(name, model, effort, system string) {
		t.Helper()
		body := <-requests
		msgs := items(body["messages"])
		if body["model"] != model || body["path"] != "/"+name+"/chat/completions" || str(body["reasoning_effort"]) != effort {
			t.Fatal(body)
		}
		if system != "" {
			if obj(msgs[0])["content"] != system {
				t.Fatal(body)
			}
			msgs = msgs[1:]
		}
		if len(msgs) != 1 || obj(msgs[0])["content"] != "q" {
			t.Fatal(body)
		}
	}
	check("z", "original", "low", "")
	check("z", "original", "low", "")
	check("z", "x", "", "")
	check("a", "y", "", "")
	check("z", "original", "", "")
	check("z", "original", "high", "sys")
	if a.Info().Model != "original" || a.Info().Effort != "low" {
		t.Fatal(a.Info())
	}
	if err := a.Update(ctx, Settings{Model: "updated", Effort: "medium"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Prompt(ctx, "agent"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, ch, "tool.finished").Text; got != "private\n" {
		t.Fatal(got)
	}
	if got := wait(t, ch, "text.delta").Text; got != "final" {
		t.Fatal(got)
	}
	wait(t, ch, "turn.finished")
	if len(requests) != 1 {
		t.Fatal(len(requests))
	}
	check("z", "updated", "medium", "")
	snap, err := GetSession(ctx, home, a.Info().ID)
	if err != nil || len(snap.Records) != 4 || snap.Info.Usage.Input != 100 {
		t.Fatal(err, snap)
	}
}
func TestPluginCompletionCancellation(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		fmt.Fprintln(w, `{"choices":[{"delta":{"content":"partial"}}]}`)
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("request not cancelled")
		}
	}))
	defer srv.Close()
	if err := SaveProvider(ctx, home, Provider{"p", "chat", srv.URL, ""}); err != nil {
		t.Fatal(err)
	}
	a, _, err := Start(ctx, Options{Home: home, Provider: "p", Model: "m", Lua: `local g=require('gior');g.mentions(function() return {label=g.llm('q')} end)`})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := a.Mentions(call); done <- err }()
	select {
	case <-started:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("request not started")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("plugin did not stop")
	}
}
