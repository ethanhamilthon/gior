package giorlib

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetryStream(t *testing.T) {
	for _, tc := range []struct{ status, want int }{{200, 4}, {401, 1}, {408, 4}, {429, 4}, {500, 4}, {502, 4}, {503, 4}, {504, 4}} {
		var count atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := count.Add(1)
			b, _ := io.ReadAll(r.Body)
			if strings.TrimSpace(string(b)) != `{"x":"y"}` {
				t.Error(string(b))
			}
			if tc.status == 429 {
				w.Header().Set("Retry-After", "8")
			}
			w.WriteHeader(tc.status)
			if tc.status == 200 {
				switch n {
				case 1:
					fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"discard"}`)
					fmt.Fprintln(w, `data: {"type":"response.failed","response":{"error":{"code":"request_timeout"}}}`)
				case 2:
					fmt.Fprintln(w, `data: {"type":"error","error":{"code":"server_error"}}`)
				case 3:
					fmt.Fprintln(w, `data: {"type":"response.failed","response":{"error":{"type":"server_error"}}}`)
				case 4:
					fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"ok"}`)
					fmt.Fprintln(w, `data: {"type":"response.completed"}`)
				}
			}
		}))
		var delays []time.Duration
		var log string
		rec, _, err := retryStream(t.Context(), Provider{"p", "responses", srv.URL, ""}, object{"x": "y"}, func(k, v string) {
			if k == "stream.retry" {
				log += v
			}
		}, func(d time.Duration) <-chan time.Time { delays = append(delays, d); return time.After(0) })
		srv.Close()
		for i, d := range delays {
			base := time.Second << i
			minDelay := base
			if tc.status == 429 {
				minDelay = 8 * time.Second
			}
			if d < minDelay || d >= minDelay+base/4 {
				t.Fatal(tc, delays)
			}
		}
		if int(count.Load()) != tc.want || (tc.status == 200) != (err == nil && rec.Text == "ok") || tc.want == 4 && (log != "1/32/33/3" || len(delays) != 3) {
			t.Fatal(tc, err, delays, log, rec)
		}
	}
}
func TestStopRetry(t *testing.T) {
	rt, o := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	a := begin(t, rt, o)
	ch := a.Event()
	wait(t, ch, "stream.retry")
	a.Stop()
	if wait(t, ch, "turn.finished").Text != "stopped" {
		t.Fatal("not stopped")
	}
}
func TestRetryAfterDate(t *testing.T) {
	now := time.Unix(0, 0).UTC()
	if retryAfter(now.Add(time.Minute).Format(http.TimeFormat), now) != time.Minute || retryAfter("invalid", now) != 0 {
		t.Fatal("unexpected retry delay")
	}
}
