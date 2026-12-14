package tui

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsageDisplay(t *testing.T) {
	for n, want := range map[int]string{0: "—", 999: "999", 1000: "1,0K", 3400: "3,4K", 64650: "64,7K", 999949: "999,9K", 999950: "1,0M", 12345678: "12,3M", 999999999: "1,0B", 1250000000: "1,3B"} {
		if got := usageValue(n); got != want {
			t.Error(n, got)
		}
	}
	for _, tc := range []struct {
		cached, base int
		want         string
	}{{0, 0, "—"}, {0, 100, "0%"}, {528, 1000, "52%"}, {900, 1000, "90%"}, {999, 1000, "99%"}, {1000, 1000, "100%"}} {
		i := g.Info{Model: strings.Repeat("model", 20), Usage: g.Usage{Input: 1015000, Output: 1500, Context: 1250000000, Cached: tc.cached, CacheBase: tc.base, LastCached: 99, LastCacheBase: 100}}
		stats := "↑1,0M ↓1,5K C" + tc.want + "/99% CTX1,3B"
		for _, w := range []int{80, ansi.StringWidth(stats), 40} {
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
	m := pickerUI(t, client.Options{})
	defer func() { m.a.Close() }()
	id := m.a.Info().ID
	if !strings.Contains(m.initial, welcome) {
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
	id = m.a.Info().ID
	got := submit("/new")
	check(got, "new session")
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
	replay(pickerUI(t, client.Options{Home: m.home, ID: id}).initial)
	snap, err := m.a.Get(m.ctx, id)
	if err != nil || len(snap.Records) != 2 {
		t.Fatal(err, snap)
	}
	if _, ok := submit("/quit").(quit); !ok {
		t.Fatal("quit")
	}
}
func TestProviderModelPicker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":[{"id":"shared"}]}`) }))
	defer srv.Close()
	m := pickerUI(t, client.Options{})
	defer m.a.Close()
	for _, name := range []string{"first", "second"} {
		if _, err := m.submit("/connect add " + name + " chat " + srv.URL + " SECRET"); err != nil {
			t.Fatal(err)
		}
	}
	cmd, err := m.submit("/model")
	if err != nil {
		t.Fatal(err)
	}
	m.update(cmd.(func() any)())
	if len(m.pick.all) != 2 {
		t.Fatal(m.pick)
	}
	m.pick.query = "first"
	m.pick.filter()
	m.update(key{name: "enter"})
	if i := m.a.Info(); i.Provider != "first" || i.Model != "shared" {
		t.Fatal(i)
	}
}
