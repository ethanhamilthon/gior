package main

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsageDisplay(t *testing.T) {
	for n, want := range map[int]string{0: "—", 999: "999", 1000: "1K", 1500: "1K", 999999: "999K", 1000000: "1M", 1015000: "1.01M", 1500000: "1.5M", 12345678: "12.34M", 999999999: "999.99M", 1000000000: "1B", 1250999999: "1.25B"} {
		if got := usageValue(n); got != want {
			t.Error(n, got)
		}
	}
	for _, tc := range []struct {
		cached, base int
		want         string
	}{{0, 0, "—"}, {0, 100, "0%"}, {528, 1000, "52%"}, {900, 1000, "90%"}, {999, 1000, "99%"}, {1000, 1000, "100%"}} {
		i := g.Info{Model: strings.Repeat("model", 20), Usage: g.Usage{Input: 1015000, Output: 1500, Context: 1250000000, Cached: tc.cached, CacheBase: tc.base}}
		stats := "↑1.01M ↓1K C" + tc.want + " CTX1.25B"
		for _, w := range []int{80, ansi.StringWidth(stats), 32} {
			s := ansi.Strip(footer(i, w))
			if !strings.HasSuffix(s, stats) || ansi.StringWidth(s) != w || strings.Contains(s, "\n") {
				t.Error(w, s)
			}
		}
	}
}
func TestCommandNotices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"Picked"}]}`)
			return
		}
		fmt.Fprintln(w, `data: {"choices":[{"message":{"content":"PastReply"}}]}`)
	}))
	defer srv.Close()
	m := pickerUI(t, g.Options{})
	defer func() { m.a.Close() }()
	id := m.a.Info().ID
	if m.initial != "" {
		t.Fatal(m.initial)
	}
	submit := func(cmd string) any {
		t.Helper()
		got, err := m.submit(cmd)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	check := func(got any, want string) {
		t.Helper()
		if got != muted+"-- "+want+reset {
			t.Fatal(got, want)
		}
	}
	check(submit("/connect add MyProvider chat "+srv.URL+" SECRET"), "connected to MyProvider")
	check(submit("/model MyModel"), "model changed to MyModel")
	check(notice("test", "My\nTitle\x1b[2J\x07"), "test My Title[2J")
	check(submit("/effort high"), "reasoning effort set to high")
	if v, err := m.submit("/connect missing"); v != nil || err == nil {
		t.Fatal(v, err)
	}
	press := func(k string) any { return m.update(key{name: k}) }
	if submit("/effort") != nil || press("esc") != nil || submit("/connect") != nil || press("enter") != nil || press("esc") != nil {
		t.Fatal("unexpected notice")
	}
	press("esc")
	submit("/effort")
	check(press("enter"), "reasoning effort set to none")
	m.update(submit("/model").(func() any)())
	check(press("enter"), "model changed to Picked")
	submit("Hello")
	for {
		ev := <-m.events
		if ev.Kind == "error" {
			t.Fatal(ev)
		}
		m.event(ev)
		if ev.Kind == "turn.finished" {
			break
		}
	}
	got := submit("/new")
	check(got, "new session "+m.a.Info().ID)
	header := muted + "-- resumed session " + id + reset + "\n"
	replay := func(s string) {
		t.Helper()
		if !strings.HasPrefix(s, header) || strings.Count(s, "-- ") != 1 || !strings.Contains(s, "PastReply") {
			t.Fatal(s)
		}
	}
	replay(submit("/resume " + id).(string))
	submit("/resume")
	m.update(key{text: id})
	replay(press("enter").(string))
	replay(pickerUI(t, g.Options{Home: m.home, ID: id}).initial)
	snap, err := g.GetSession(m.ctx, m.home, id)
	if err != nil || len(snap.Records) != 2 {
		t.Fatal(err, snap)
	}
	if _, ok := submit("/quit").(quit); !ok {
		t.Fatal("quit")
	}
}
