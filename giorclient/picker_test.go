package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
)

func TestPickerSpacing(t *testing.T) {
	p := &picker{matches: []choice{{label: "a"}, {label: "b"}, {label: "c"}, {label: "d"}, {label: "e"}, {label: "f"}, {label: "g"}}, index: 6}
	m := ui{width: 80, height: 24, pick: p}
	lines, _ := m.layout()
	menu := lines[3 : len(lines)-1]
	want := []string{"", "  b", "  c", "  d", "  e", "  f", "> g", ""}
	if len(menu) != len(want) {
		t.Fatal(menu)
	}
	for i, row := range menu {
		if ansi.Strip(row) != want[i] {
			t.Fatalf("row %d: %q", i, row)
		}
	}
	for m.height = 6; m.height < 15; m.height++ {
		lines, _ = m.layout()
		if len(lines) > m.height-2 || ansi.Strip(lines[len(lines)-3]) != "> g" {
			t.Fatalf("height %d: %q", m.height, lines)
		}
	}
}
func pickerUI(t *testing.T, o g.Options) *ui {
	t.Helper()
	if o.Home == "" {
		o.Home = t.TempDir()
	}
	m, err := newUI(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.a.Close)
	m.width, m.height = 80, 24
	return m
}

func TestDirectoryPicker(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".hidden"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		filepath.Join(home, "init.lua"):             `require('gior').mentions(function() return {aaa='extra'} end)`,
		filepath.Join(root, ".hidden", "two words"): "", filepath.Join(root, ".gitignore"): "z", filepath.Join(root, "z"): "",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := pickerUI(t, g.Options{Home: home, CWD: root})
	press := func(k string) any { return m.update(key{name: k}) }
	load := func(k string) {
		t.Helper()
		if v := m.update(press(k).(func() any)()); v != nil {
			t.Fatal(v)
		}
	}
	load("@")
	if a := m.pick.matches; len(a) != 4 || a[0].label != ".hidden/" || a[1].label != ".gitignore" || a[2].label != "z" || a[3].value != "extra" {
		t.Fatal(a)
	}
	m.update(key{text: "hid"})
	load("tab")
	if !strings.Contains(promptText(m), "@.hidden/") || m.pick.matches[0].label != "two words" {
		t.Fatal(promptText(m))
	}
	if press("tab") != nil {
		t.Fatal("opened file")
	}
	load("backspace")
	load("tab")
	press("enter")
	if m.input.Value() != `@"`+filepath.Join(root, ".hidden", "two words")+`" ` {
		t.Fatal(m.input)
	}
	load("@")
	press("enter")
	if !strings.HasSuffix(m.input.Value(), "@"+filepath.Join(root, ".hidden")+"/ ") {
		t.Fatal(m.input)
	}
	load("@")
	m.update(key{text: "aaa"})
	press("enter")
	if !strings.HasSuffix(m.input.Value(), "@"+filepath.Join(root, "extra")+" ") || !strings.Contains(promptText(m), accent+"@aaa") || !strings.Contains(promptText(m), accent+"@two words") {
		t.Fatal(m.input.Value(), promptText(m))
	}
	late := press("@").(func() any)
	press("esc")
	load("@")
	load("tab")
	m.update(late())
	if m.pick.matches[0].label != "two words" {
		t.Fatal("stale result")
	}
}

func TestProviderPicker(t *testing.T) {
	m := pickerUI(t, g.Options{})
	press := func(names ...string) {
		t.Helper()
		for _, name := range names {
			if v := m.update(key{name: name}); v != nil {
				t.Fatal(v)
			}
		}
	}
	m.input.SetValue("/con")
	press("enter")
	if len(m.pick.all) != 1 || m.pick.all[0].label != "+ new provider" {
		t.Fatal(m.pick)
	}
	press("enter")
	for _, value := range []string{"demo", "chat", "https://example.invalid", "SECRET"} {
		m.update(key{text: value, Paste: true})
		if strings.Contains(promptText(m), "SECRET") {
			t.Fatal("key exposed")
		}
		if value == "SECRET" {
			if got := m.update(key{name: "enter"}); got != muted+"-- connected to demo"+reset {
				t.Fatal(got)
			}
		} else {
			press("enter")
		}
	}
	if m.pick.all[1].label != "demo/chat: https://example.invalid" || len(m.history) != 0 {
		t.Fatal("unexpected list or history")
	}
	press("down", "enter", "esc", "enter", "enter", "enter", "enter")
	m.update(key{text: "/v1"})
	press("enter", "enter")
	ps, err := g.ListProviders(m.ctx, m.home)
	if err != nil || len(ps) != 1 || ps[0].Key != "SECRET" || !strings.HasSuffix(ps[0].URL, "/v1") {
		t.Fatal("edit failed", err)
	}
	press("down", "enter", "down", "enter", "enter", "enter", "down", "enter")
	if len(m.pick.all) != 1 {
		t.Fatal(m.pick)
	}
}

func TestSlashFallback(t *testing.T) {
	m := pickerUI(t, g.Options{Provider: "missing", Model: "demo"})
	for _, text := range []string{"/copy", "/pick", "/help", "/plugins", "/users/demo", "/something else  "} {
		m.input.SetValue(text)
		if isCommand(text) || m.slash() != nil {
			t.Fatal(text)
		}
	}
	if v := m.update(key{name: "enter"}); v != nil || !m.busy {
		t.Fatal(v)
	}
	timeout := time.After(3 * time.Second)
	for {
		select {
		case e, ok := <-m.events:
			if !ok || e.Kind == "error" {
				t.Fatal(e)
			}
			if e.Kind == "input.accepted" {
				if e.Text != "/something else  " {
					t.Fatal(e)
				}
				return
			}
		case <-timeout:
			t.Fatal("prompt not accepted")
		}
	}
}
func TestRootMentions(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "one", "two", "three"), 0700); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	m := pickerUI(t, g.Options{CWD: root, Lua: `require('gior').mentions(function() require('client').count();return {special='extra'} end)`, Package: g.LuaPackage{"count": func(context.Context, []any) (any, error) { calls.Add(1); return nil, nil }}})
	check := func(k, label string, n int32, extra bool) {
		t.Helper()
		m.update(m.update(key{name: k}).(func() any)())
		a := m.pick.matches
		if calls.Load() != n || len(a) == 0 || a[0].label != label || len(a) != 1 && !extra || extra && (len(a) != 2 || a[1].value != "extra") {
			t.Fatal(k, a, calls.Load())
		}
	}
	check("@", "one/", 1, true)
	check("tab", "two/", 1, false)
	check("tab", "three/", 1, false)
	check("backspace", "two/", 1, false)
	check("backspace", "one/", 2, true)
	m.update(key{name: "esc"})
	m.busy = true
	check("@", "one/", 2, false)
}
