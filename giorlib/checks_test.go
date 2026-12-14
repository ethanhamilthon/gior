package giorlib

import (
	"fmt"

	"net/http"
	"net/http/httptest"

	"strings"
	"testing"
)

func TestStreamVariants(t *testing.T) {
	for _, tc := range []struct {
		name, wire, want string
		failed           bool
	}{
		{"multiline", "data: {\"choices\":\r\ndata: [{\"delta\":{\"content\":\"hello\"}}]}\r\n\r\ndata: [DONE]\r\n\r\n", "hello", false},
		{"json", `{"choices":[{"message":{"content":"ok"}}]}`, "ok", false},
		{"broken", "data: {\"choices\":[]}", "", true},
		{"truncated", "data: {\"choices\":[{\"finish_reason\":\"length\"}]}", "", true},
		{"bad", "data: {\"choices\":", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.wire) }))
			defer srv.Close()
			var b strings.Builder
			rec, _, err := streamAttempt(t.Context(), Provider{Protocol: "chat", URL: srv.URL}, object{}, func(kind, text string) {
				if kind == "text.delta" {
					b.WriteString(text)
				}
			})
			if (err != nil) != tc.failed || rec.Text != tc.want || b.String() != tc.want {
				t.Fatalf("record=%q deltas=%q err=%v", rec.Text, b.String(), err)
			}
		})
	}
}
