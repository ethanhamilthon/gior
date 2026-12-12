//go:build live

package giorlib

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive uses an explicit, untracked local JSON file, never environment credentials.
func TestLive(t *testing.T) {
	raw, err := os.ReadFile("../live.local.json")
	if os.IsNotExist(err) {
		t.Skip("opt-in only")
	}
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Provider Provider
		Model    string
	}
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatal("invalid live.local.json")
	}
	for _, cfg := range cases {
		t.Run(cfg.Provider.Protocol, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 60*time.Second)
			defer stop()
			r, u, err := generate(ctx, cfg.Provider, Info{Model: cfg.Model}, "Return OK. Do not use tools.", []Record{{Role: "user", Text: "Reply OK"}}, func(string, string) {})
			if err != nil || !strings.Contains(r.Text, "OK") || u.Input == 0 || u.Output == 0 {
				t.Fatal("live response or usage check failed")
			}
		})
	}
}
