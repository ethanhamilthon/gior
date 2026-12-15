package giorlib

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestModelDiscovery(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Title") != "Gior" {
			t.Error("missing custom header")
		}
		fmt.Fprint(w, `{"data":[{"id":"x"},{"id":"z"}]}`)
	}))
	defer s.Close()
	r, err := Open(Options{Database: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := CallContext{Runtime: r, Context: context.Background()}
	call := func(name string, a ...any) {
		_, e := api(c, name, a)
		if e != nil {
			t.Fatal(e)
		}
	}
	call("provider.create", object{"name": "a", "protocol": "chat", "url": s.URL, "headers": object{"X-Title": "Gior"}, "models": object{"x": object{"context": int64(400000), "name": "X", "price": object{"input": 1.25}}, "y": object{}}})
	check := func(n int, fail bool) {
		v, errs, e := r.models(c.Context, "a")
		if e != nil || len(v) != n || obj(v[0])["name"] != "X" || (errs["a"] != nil) != fail {
			t.Fatal(v, errs, e)
		}
	}
	check(3, false)
	s.Close()
	check(2, true)
	call("provider.update", object{"name": "a", "discover": false})
	check(2, false)
}

// Check model IDs on the wire without paying for a second live model.
func TestMidTurnModelChange(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct{ Model string }
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		n := requests.Add(1)
		want := "first"
		if n == 3 {
			want = "second"
		}
		if body.Model != want {
			t.Errorf("request %d: got model %s, want %s", n, body.Model, want)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"id":"call","function":{"name":"lua","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\n", encoded(object{"code": "switch_model()"}))
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100000,"completion_tokens":10000}}`+"\n\n")
		}
	}))
	defer server.Close()
	ctx := t.Context()
	r, err := Open(Options{Database: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.saveProvider(ctx, provider{Name: "test", Protocol: "chat", URL: server.URL, Models: map[string]object{
		"first": {"price": object{"input": 2, "output": 5}}, "second": {"price": object{"input": 4, "output": 10}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Load(ctx, "switch", map[string]string{"init": `
local g = require('gior')
g.fn('switch_model',function() g.session.update{model='second'} end)`}); err != nil {
		t.Fatal(err)
	}
	id := r.Draft(Info{Provider: "test", Model: "first"})
	for _, want := range []int32{2, 3} {
		turn, err := r.Turn(ctx, TurnOptions{SessionID: id, Input: Input{Text: "go"}})
		if err != nil {
			t.Fatal(err)
		}
		for ev := range turn.Event() {
			if ev.Kind == "error" {
				t.Fatal(ev.Text)
			}
		}
		if requests.Load() != want {
			t.Fatalf("expected %d requests, got %d", want, requests.Load())
		}
	}
	snapshot, err := r.Session(ctx, id)
	if err != nil || !snapshot.Info.Usage.HasCost || snapshot.Info.Usage.CostUSD != 0.75 {
		t.Fatalf("unexpected cost after switch: %+v, %v", snapshot.Info.Usage, err)
	}
}
func TestStepPrices(t *testing.T) {
	var total Usage
	total.addCost(Usage{Input: 1000000, Cached: 600000, CacheWrite: 100000, Output: 100000}, object{"input": 2.0, "output": 10.0, "cache_read": 0.5, "cache_write": 3.0})
	total.addCost(Usage{Input: 100000, Cached: 50000}, object{"input": 8.0, "output": 40.0})
	if !total.HasCost || total.PartialCost || total.CostUSD != 3 {
		t.Fatal(total)
	}
	total.addCost(Usage{Input: 10}, nil)
	if !total.PartialCost || total.CostUSD != 3 {
		t.Fatal(total)
	}
}
