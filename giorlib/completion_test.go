package giorlib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"testing"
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
			rt, openErr := Open(Options{Database: home + "/main.db"})
			if openErr != nil {
				t.Fatal(openErr)
			}
			defer rt.Close()
			if err := rt.SaveProvider(ctx, Provider{"p", proto, srv.URL, "key"}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(encoded(payload(proto, Info{}, "agent", nil, true)["tools"]), `"lua"`) {
				t.Fatal("missing agent tools")
			}
			for _, custom := range []bool{true, false} {
				o := CompletionOptions{Provider: "p", Model: "m", Effort: "none"}
				if custom {
					o.System = "sys"
					o.Effort = "high"
				}
				text, u, err := rt.Complete(ctx, "question", o)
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
			if sessions, err := rt.Sessions(ctx); err != nil || len(sessions) != 0 {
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
	rt, openErr := Open(Options{Database: home + "/main.db"})
	if openErr != nil {
		t.Fatal(openErr)
	}
	defer rt.Close()
	if err := rt.SaveProvider(ctx, Provider{"p", "chat", srv.URL, "token-SECRET"}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"", "unknown", "fail", "tool", "cancel"} {
		o := CompletionOptions{Provider: "p", Model: m}
		if m == "unknown" {
			o.Provider = m
		}
		text, _, err := rt.Complete(ctx, "q", o)
		if err == nil || text != "" || strings.Contains(err.Error(), "SECRET") || m == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatal(m, text, err)
		}
	}
}
