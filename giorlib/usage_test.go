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
			o, a, ch := fixture(t, proto, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, <-wire) })
			turn := func(input, hit int, want Usage) {
				t.Helper()
				wire <- usageWire(proto, input, hit)
				if err := a.Prompt(ctx, "hi"); err != nil {
					t.Fatal(err)
				}
				ev := wait(t, ch, "turn.finished")
				if *ev.Usage != want {
					t.Fatal(*ev.Usage, want)
				}
			}
			start := func(id string) {
				t.Helper()
				a.Close()
				o.ID = id
				var err error
				a, ch, err = Start(ctx, o)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(a.Close)
			}
			for _, hit := range []int{-1, 999} {
				turn(1000, hit, Usage{Input: 1000, Cached: max(0, hit), CacheBase: map[int]int{-1: 0, 999: 1000}[hit], Context: 1000, LastCached: max(0, hit), LastCacheBase: map[int]int{-1: 0, 999: 1000}[hit]})
				start("")
				if a.Info().Usage != (Usage{}) {
					t.Fatal(a.Info())
				}
			}
			miss := Usage{Input: 100, CacheBase: 100, Context: 100, LastCacheBase: 100}
			turn(100, 0, miss)
			start(a.Info().ID)
			if a.Info().Usage != miss {
				t.Fatal(a.Info())
			}
			turn(900, 900, Usage{Input: 1000, Cached: 900, CacheBase: 1000, Context: 900, LastCached: 900, LastCacheBase: 900})
			turn(500, -1, Usage{Input: 1500, Cached: 900, CacheBase: 1000, Context: 500})
		})
	}
}
