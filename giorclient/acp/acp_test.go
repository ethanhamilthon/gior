package acp

import (
	"encoding/json"
	"github.com/ethanhamilthon/gior/giorclient/client"
	"io"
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
 g.provider.create{name=name,protocol='chat',url='http://localhost',discover=false,models={one={name='One'}}}
end`}
	p := start(t, o)
	r := p.call("session/new", object{"cwd": o.CWD, "mcpServers": []object{}})
	opts := r["configOptions"].([]any)
	if len(opts) != 2 || len(opts[0].(object)["options"].([]any)) != 2 {
		t.Fatal(opts)
	}
	for id, v := range map[string]string{"effort": "high", "model": "beta/one"} {
		r2 := p.call("session/set_config_option", object{"sessionId": r["sessionId"], "configId": id, "value": v})
		opts = r2["configOptions"].([]any)
	}
	if opts[0].(object)["currentValue"] != "beta/one" || opts[1].(object)["currentValue"] != "high" {
		t.Fatal(opts)
	}
}
