package rpc

import (
	"encoding/json"
	"github.com/ethanhamilthon/gior/giorclient/client"
	"io"
	"testing"
	"time"
)

func TestInteractiveCommand(t *testing.T) {
	input, w := io.Pipe()
	reader, out := io.Pipe()
	defer reader.Close()
	defer w.Close()
	done := make(chan error, 1)
	go func() {
		done <- Serve(t.Context(), client.Options{Home: t.TempDir(), NoPlugins: true}, input, out)
		out.Close()
	}()
	timer := time.AfterFunc(5*time.Second, func() { w.Close(); reader.Close() })
	defer timer.Stop()
	enc, dec := json.NewEncoder(w), json.NewDecoder(reader)
	send := func(v map[string]any) {
		v["jsonrpc"] = "2.0"
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	read := func() map[string]any {
		var v map[string]any
		if err := dec.Decode(&v); err != nil || v["error"] != nil {
			t.Fatal(v, err)
		}
		return v
	}
	send(map[string]any{"id": 1, "method": "start"})
	read()
	send(map[string]any{"id": 2, "method": "command.run", "params": map[string]string{"ns": "__builtin", "name": "effort"}})
	var finished, started bool
	for !finished || !started {
		v := read()
		switch v["method"] {
		case "client.pick":
			send(map[string]any{"id": v["id"], "result": 4})
		case "command.finished":
			finished = true
			if v["params"].(map[string]any)["error"] != nil {
				t.Fatal(v)
			}
		case nil:
			started = true
		}
	}
	send(map[string]any{"id": 3, "method": "info"})
	if v := read(); v["result"].(map[string]any)["Effort"] != "high" {
		t.Fatal(v)
	}
	w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
