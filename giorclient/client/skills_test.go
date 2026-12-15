package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	g "github.com/ethanhamilthon/gior/giorlib"
)

func TestBuiltinSkills(t *testing.T) {
	modes := []string{"tui", "rpc", "acp"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
					t.Errorf("bad chat request: %v", err)
					http.Error(w, "bad request", 400)
					return
				}
				system := req.Messages[0].Content
				if !strings.Contains(system, "You are running in "+mode+" mode.") {
					t.Error("missing mode")
				}
				for _, name := range []string{"gior", "plugins", "tui", "rpc", "acp", "commands"} {
					want := name != "commands"
					if strings.Contains(system, "\n"+name+": ") != want {
						t.Errorf("skill %s: expected advertised=%v", name, want)
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if req.Messages[len(req.Messages)-1].Role == "user" {
					code := fmt.Sprintf(`print(#skill('gior') > 0, skill('plugins'):find('send_image',1,true) ~= nil, #skill('%s') > 0)`, mode)
					if mode == "tui" {
						code += `; assert(skill('tui'):find('/new:',1,true) and skill('tui'):find('/connect:',1,true))`
					}
					args, _ := json.Marshal(map[string]string{"code": code})
					fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"id":"read","function":{"name":"lua","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\n", args)
				} else {
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\n")
				}
			}))
			defer server.Close()
			ctx := t.Context()
			o := Options{Home: t.TempDir(), CWD: t.TempDir(), Mode: mode, NoPlugins: true, Provider: "fake", Model: "demo",
				NativeHelp: "/new: start a new session\n",
				Source:     fmt.Sprintf(`local g=require('gior'); if #g.provider.list()==0 then g.provider.create{name='fake',protocol='chat',url=%q,discover=false} end`, server.URL)}
			c, err := Open(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			if err := c.Select(ctx, o); err != nil {
				t.Fatal(err)
			}
			turn, err := c.Prompt(ctx, g.Input{Text: "skills"})
			if err != nil {
				t.Fatal(err)
			}
			var output string
			reads := 0
			for ev := range turn.Event() {
				switch ev.Kind {
				case "skill.read":
					reads++
				case "error":
					t.Error(ev.Text)
				case "tool.finished":
					output = ev.Text
				}
			}
			if reads < 3 {
				t.Errorf("missing skill events: %d", reads)
			}
			if strings.Join(strings.Fields(output), " ") != "true true true" {
				t.Errorf("skill lookup: %q", output)
			}
		})
	}
}
