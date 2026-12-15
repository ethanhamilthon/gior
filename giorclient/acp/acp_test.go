package acp

import (
	"encoding/json"
	"fmt"
	"github.com/ethanhamilthon/gior/giorclient/client"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type peer struct {
	t       *testing.T
	send    *json.Encoder
	receive *json.Decoder
	updates []object
}

func start(t *testing.T, o client.Options) *peer {
	ctx := t.Context()
	in, writer := io.Pipe()
	reader, out := io.Pipe()
	done := make(chan error, 1)
	go func() { err := Serve(ctx, o, in, out); out.CloseWithError(err); in.CloseWithError(err); done <- err }()
	t.Cleanup(func() {
		writer.Close()
		io.Copy(io.Discard, reader)
		reader.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	p := &peer{t: t, send: json.NewEncoder(writer), receive: json.NewDecoder(reader)}
	p.call("initialize", object{"protocolVersion": 1, "clientCapabilities": object{}})
	return p
}
func (p *peer) call(method string, params object) object {
	p.t.Helper()
	if err := p.send.Encode(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}); err != nil {
		p.t.Fatal(err)
	}
	for {
		var msg object
		if err := p.receive.Decode(&msg); err != nil {
			p.t.Fatal(err)
		}
		if msg["method"] == "session/update" {
			p.updates = append(p.updates, msg["params"].(object)["update"].(object))
			continue
		}
		if msg["result"] == nil {
			p.t.Fatal(msg)
		}
		return msg["result"].(object)
	}
}
func TestConfig(t *testing.T) {
	o := client.Options{Home: t.TempDir(), CWD: t.TempDir(), Provider: "alpha", Model: "one", Source: `
local g=require('gior')
for _,name in ipairs({'alpha','beta'}) do
 g.provider.create{name=name,protocol='chat',url='http://localhost',discover=false,models={one={name='One',context=name=='beta' and 200000 or nil}}}
end`}
	workspace := o.CWD
	o.CWD = ""
	p := start(t, o)
	r := p.call("session/new", object{"cwd": workspace, "mcpServers": []object{}})
	p.call("session/prompt", object{"sessionId": r["sessionId"], "prompt": []object{{"type": "text", "text": "/usage"}}})
	if len(p.updates) != 3 || p.updates[1]["size"] != float64(1000000) || p.updates[2]["sessionUpdate"] != "agent_message_chunk" {
		t.Fatal(p.updates)
	}
	opts := r["configOptions"].([]any)
	if len(opts) != 2 || len(opts[0].(object)["options"].([]any)) != 2 {
		t.Fatal(opts)
	}
	for id, v := range map[string]string{"effort": "high", "model": "beta/one"} {
		r2 := p.call("session/set_config_option", object{"sessionId": r["sessionId"], "configId": id, "value": v})
		opts = r2["configOptions"].([]any)
	}
	p.call("session/prompt", object{"sessionId": r["sessionId"], "prompt": []object{{"type": "text", "text": "/usage"}}})
	if u := p.updates[len(p.updates)-2]; u["sessionUpdate"] != "usage_update" || u["size"] != float64(200000) {
		t.Fatal(u)
	}
	if opts[0].(object)["currentValue"] != "beta/one" || opts[1].(object)["currentValue"] != "high" {
		t.Fatal(opts)
	}
}
func TestTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Role string } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if req.Messages[len(req.Messages)-1].Role == "user" {
			args, _ := json.Marshal(object{"code": `write('out','abc');append('out','d'); print('result')`})
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"id":"lua-1","function":{"name":"lua","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\n", args)
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":7}}`+"\n\n")
		}
	}))
	defer srv.Close()
	o := client.Options{Home: t.TempDir(), CWD: t.TempDir(), Provider: "fake", Model: "demo", Source: fmt.Sprintf(`require('gior').provider.create{name='fake',protocol='chat',url=%q,discover=false}`, srv.URL)}
	p := start(t, o)
	sid := p.call("session/new", object{"cwd": o.CWD})["sessionId"]
	p.call("session/prompt", object{"sessionId": sid, "prompt": []object{{"type": "text", "text": "run"}}})
	if u := p.updates[len(p.updates)-1]; u["sessionUpdate"] != "usage_update" || u["used"] != float64(107) {
		t.Fatal(u)
	}
	for _, u := range p.updates {
		if u["sessionUpdate"] == "tool_call_update" {
			input := u["rawInput"].(object)
			if u["title"] != "Lua" || input["command"] != input["code"] || input["code"] != `write('out','abc');append('out','d'); print('result')` {
				t.Fatal(u)
			}
			parts := u["content"].([]any)
			if len(parts) != 4 || parts[2].(object)["newText"] != "abcd" || u["rawOutput"] != "result\n" {
				t.Fatal(u)
			}
			list := p.call("session/list", object{})["sessions"].([]any)
			if len(list) != 1 || list[0].(object)["sessionId"] != sid {
				t.Fatal(list)
			}
			p.updates = nil
			p.call("session/load", object{"sessionId": sid, "cwd": o.CWD})
			if len(p.updates) < 4 {
				t.Fatal(p.updates)
			}
			return
		}
	}
	t.Fatal(p.updates)
}
