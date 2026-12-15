package tui

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
	"testing"
)

func TestFooterMetadata(t *testing.T) {
	info := g.Info{Model: "test", Usage: g.Usage{Input: 7000000, Output: 27000, Context: 104400, Cached: 94, CacheBase: 100, LastCached: 98, LastCacheBase: 100, CostUSD: 1.00199, HasCost: true}}
	base := "↑7,0M ↓27,0K C94%/98% CTX104,4K"
	for _, tc := range []struct {
		meta   client.ModelInfo
		suffix string
	}{
		{client.ModelInfo{}, ""},
		{client.ModelInfo{Context: 128000}, "/128K"},
		{client.ModelInfo{Priced: true}, " $1.002"},
		{client.ModelInfo{Context: 1000000, Priced: true}, "/1M $1.002"},
	} {
		got := ansi.Strip(tokens{}.footer(info, tc.meta, 80))
		if ansi.StringWidth(got) != 80 || !strings.HasSuffix(got, base+tc.suffix) {
			t.Fatal(got)
		}
	}
}
