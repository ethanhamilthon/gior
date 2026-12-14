package giorlib

import (
	"fmt"
	"net/http"
	"testing"
)

// Messages reports uncached, read and created tokens separately. The other
// protocols include cache hits in their input totals.
func usageWire(proto string, input, cached int) string {
	details := object{}
	if cached >= 0 {
		details["cached_tokens"] = cached
	}
	switch proto {
	case "chat":
		return encoded(object{"choices": []any{object{"finish_reason": "stop"}}, "usage": object{"prompt_tokens": input, "prompt_tokens_details": details}})
	case "responses":
		return encoded(object{"type": "response.completed", "response": object{"usage": object{"input_tokens": input, "input_tokens_details": details}}})
	default:
		u := object{"input_tokens": input}
		if cached >= 0 {
			u["cache_read_input_tokens"] = cached
			u["input_tokens"] = 0
			u["cache_creation_input_tokens"] = input - cached
		}
		return encoded(object{"type": "message_start", "message": object{"usage": u}}) + "\n" + `{"type":"message_stop"}`
	}
}
func TestCacheSessionTotals(t *testing.T) {
	for _, proto := range []string{"chat", "messages", "responses"} {
		t.Run(proto, func(t *testing.T) {
			ctx := t.Context()
			wire := make(chan string, 1)
			rt, o := fixture(t, proto, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, <-wire) })
			turn := func(input, hit int, want Usage) {
				t.Helper()
				wire <- usageWire(proto, input, hit)
				a := begin(t, rt, o)
				o.SessionID = a.SessionID()
				ev := wait(t, a.Event(), "turn.finished")
				for range a.Event() {
				}
				if *ev.Usage != want {
					t.Fatal(*ev.Usage, want)
				}
			}
			start := func(id string) {
				t.Helper()
				o.SessionID = id
			}
			for _, hit := range []int{-1, 999} {
				turn(1000, hit, Usage{Input: 1000, Cached: max(0, hit), CacheBase: map[int]int{-1: 0, 999: 1000}[hit], Context: 1000, LastCached: max(0, hit), LastCacheBase: map[int]int{-1: 0, 999: 1000}[hit]})
				start("")

			}
			miss := Usage{Input: 100, CacheBase: 100, Context: 100, LastCacheBase: 100}
			turn(100, 0, miss)
			s, err := rt.Session(ctx, o.SessionID)
			if err != nil || s.Info.Usage != miss {
				t.Fatal(err, s.Info)
			}
			turn(900, 900, Usage{Input: 1000, Cached: 900, CacheBase: 1000, Context: 900, LastCached: 900, LastCacheBase: 900})
			turn(500, -1, Usage{Input: 1500, Cached: 900, CacheBase: 1000, Context: 500})
		})
	}
}
