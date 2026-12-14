package tui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
	"github.com/ethanhamilthon/gior/giorclient/rpc"
	g "github.com/ethanhamilthon/gior/giorlib"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRPC(t *testing.T) {
	var in, out bytes.Buffer
	for i, method := range []string{"listSessions", "listPlugins", "start", "info", "reload", "listProviders", "close", "start", "close"} {
		fmt.Fprintf(&in, `{"jsonrpc":"2.0","method":%q,"id":%d}`+"\n", method, i)
	}
	if err := rpc.Serve(t.Context(), client.Options{Home: t.TempDir()}, &in, &out); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&out)
	replies := 0
	for decoder.More() {
		var r struct {
			ID     *int
			Error  any
			Method string
		}
		if err := decoder.Decode(&r); err != nil {
			t.Fatal(err)
		}
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		if r.ID != nil {
			if *r.ID != replies {
				t.Fatal(*r.ID)
			}
			replies++
		} else if r.Method != "event" {
			t.Fatal(r)
		}
	}
	if replies != 9 {
		t.Fatal(replies)
	}
}
func TestRPCInvalidInputAndEOF(t *testing.T) {
	in := strings.NewReader(`not-json
{"jsonrpc":"2.0","id":true,"method":"start"}
{"jsonrpc":"2.0","id":"x","method":"start","params":null}
{"jsonrpc":"2.0","id":2,"method":"pick"}
{"jsonrpc":"2.0","method":"unknown"}
{"jsonrpc":"2.0","id":3,"method":"start"}
{"jsonrpc":"2.0","method":"stop"}
`)
	var out bytes.Buffer
	if err := rpc.Serve(t.Context(), client.Options{Home: t.TempDir()}, in, &out); err != nil {
		t.Fatal(err)
	}
	var got []string
	dec := json.NewDecoder(&out)
	for dec.More() {
		var r struct {
			ID    json.RawMessage
			Error struct {
				Code    int
				Message string
			}
			Method string
		}
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		if r.Method != "event" {
			got = append(got, fmt.Sprintf("%s:%d", r.ID, r.Error.Code))
		}
	}
	if strings.Join(got, " ") != `null:-32700 null:-32600 "x":-32602 2:-32601 3:0` {
		t.Fatal(got)
	}
}

func TestCommands(t *testing.T) {
	ctx := t.Context()
	o := client.Options{Home: t.TempDir()}
	m, err := newUI(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.a.Close() }()
	id := m.a.Info().ID
	for _, cmd := range []string{"/connect add demo chat http://localhost:1234/v1 KEY", "/model demo-model", "/effort high", "/new", "/resume " + id} {
		if _, err := m.submit(cmd); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
	if !strings.Contains(promptText(m), "demo-model") || m.a.Info().Effort != "high" {
		t.Fatal(m.a.Info())
	}
}
func TestPickersAndHistory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := newUI(t.Context(), client.Options{Home: t.TempDir(), CWD: dir})
	dir, _ = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	press := func(name string) { m.update(key{name: name}) }
	m.width = 48
	load := m.update(key{name: "@"}).(func() any)
	m.update(key{text: "sample"})
	if !strings.Contains(promptText(m), "@sample") {
		t.Fatal("missing pending query")
	}
	m.update(load())
	if !strings.Contains(promptText(m), "sample.go") {
		t.Fatal(promptText(m))
	}
	press("enter")
	if m.input.Value() != "@"+filepath.Join(dir, "sample.go")+" " {
		t.Fatal(m.input.Value())
	}
	m.input.SetValue("/effort low")
	press("enter")
	press("up")
	if m.input.Value() != "/effort low" {
		t.Fatal(m.input.Value())
	}
	m.input.Reset()
	if _, err = m.submit("/connect add demo chat https://example.invalid"); err != nil {
		t.Fatal(err)
	}
	m.submit("/connect")
	if m.pick == nil {
		t.Fatal("provider picker")
	}
	press("esc")
	m.submit("/resume")
	if m.pick != nil {
		t.Fatal("unprompted sessions must not be persisted")
	}
	press("esc")
	m.update(modelList{token: m.request, ids: []string{"demo-model"}})
	press("enter")
	if m.a.Info().Model != "demo-model" {
		t.Fatal(m.a.Info())
	}
}
func TestInline(t *testing.T) {
	m, err := newUI(t.Context(), client.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.a.Close()
	m.input.SetValue("/mo")
	if !strings.Contains(promptText(m), "/model") {
		t.Fatal(promptText(m))
	}
	m.update(key{name: "tab"})
	if m.input.Value() != "/mo" {
		t.Fatal(m.input.Value())
	}
	m.input.SetValue("hello\n世界")
	for _, w := range []int{80, 12, 3, 1} {
		m.width = w
		s := ansi.Strip(promptText(m))
		if w == 80 && !strings.Contains(s, "hello"+spaces(73)+"\r\n 世界") {
			t.Fatal(s)
		}
		for _, line := range strings.Split(s, "\r\n") {
			if ansi.StringWidth(line) >= w {
				t.Fatalf("width %d: %q", w, line)
			}
		}
	}
	m.width = 80
	var got string
	for _, e := range []g.Event{{Kind: "text.delta", Text: "one\ntw"}, {Kind: "text.delta", Text: "o"}, {Kind: "turn.finished", Text: "completed"}} {
		got += m.event(e)
	}
	if got != "\none\ntwo\n" || m.last != "one\ntwo" {
		t.Fatal(got, m.last)
	}
}
func TestKeys(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("a界\x1b[Db\x1b[200~x\r\n/quit\x1b[201~"))
	var e editor
	for range 5 {
		k, err := nextKey(r)
		if err != nil {
			t.Fatal(err)
		}
		e.edit(k)
	}
	if e.Value() != "abx\n/quit界" {
		t.Fatal(e.Value())
	}
}
func TestComposerNavigation(t *testing.T) {
	m := ui{width: 9, height: 7, history: []string{"older"}}
	m.update(key{Paste: true, text: "界ab\r\n12"})
	m.update(key{name: "up"})
	if m.input.left != "界" {
		t.Fatal(m.input)
	}
	m.update(key{name: "down"})
	m.update(key{name: "alt+enter"})
	if m.input.Value() != "界ab\n12\n" {
		t.Fatal(m.input)
	}
	m.input.SetValue("abcdefghi")
	m.update(key{name: "up"})
	if m.input.left != "abc" {
		t.Fatal(m.input)
	}
	m.update(key{name: "down"})
	if m.input.left != "abcdefghi" {
		t.Fatal(m.input)
	}
	m.input.SetValue("a\nb\nc\nd")
	m.busy = true
	frame := ansi.Strip(promptText(&m))
	if strings.Count(frame, "\n") != 4 || !strings.Contains(frame, " d ") || m.clearPrompt() != "\r\x1b[2A\x1b[J" {
		t.Fatalf("%q", frame)
	}
}
func promptText(m *ui) string { lines, _ := m.layout(); return strings.Join(lines, "\r\n") }
func TestStableComposer(t *testing.T) {
	m := &ui{width: 80, height: 24}
	m.input.SetValue("draft")
	var d display
	d.draw(m, "")
	for _, e := range []g.Event{{Kind: "turn.started"}, {Kind: "text.delta", Text: "hello"}, {Kind: "text.delta", Text: "!\n"}, {Kind: "turn.finished", Text: "completed"}} {
		frame := d.draw(m, m.event(e))
		if strings.Contains(frame, "draft") || strings.Contains(frame, "48;2;") || strings.Contains(frame, "\x1b[J") {
			t.Fatalf("redrew composer: %q", frame)
		}
	}
	if d.draw(m, "") != "" {
		t.Fatal("idle repaint")
	}
	if got := m.event(g.Event{Kind: "input.accepted", Text: "draft"}); got != "\n"+strings.Join(d.lines[:3], "\n")+"\n" {
		t.Fatalf("user block: %q", got)
	}
	for _, seq := range []string{"\x1b[13;2u", "\x1b[27;2;13~"} {
		k, err := nextKey(bufio.NewReader(strings.NewReader(seq)))
		if err != nil {
			t.Fatal(err)
		}
		m.update(k)
	}
	if m.input.Value() != "draft\n\n" {
		t.Fatal(m.input)
	}
}
func TestComposerAnchor(t *testing.T) {
	m := ui{width: 80, height: 24}
	var d display
	d.draw(&m, "")
	for range 3 {
		m.input.SetValue("a\nb\nc")
		d.draw(&m, "")
		anchor := d.bottom
		m.input.SetValue("a")
		d.draw(&m, "")
		if d.bottom != anchor {
			t.Fatal("gap after shrink")
		}
		d.draw(&m, "one\n")
		if d.bottom != anchor+1 {
			t.Fatal("did not consume free space")
		}
	}
	m.input.SetValue("/")
	m.update(key{name: "down"})
	d.draw(&m, "")
	anchor := d.bottom
	if !strings.Contains(ansi.Strip(promptText(&m)), "> /model") {
		t.Fatal(d.lines)
	}
	m.update(key{name: "esc"})
	d.draw(&m, "")
	if d.bottom != anchor {
		t.Fatal("gap after dismissal")
	}
	m.height = 12
	d.draw(&m, "")
	if d.bottom+len(d.lines) > m.height {
		t.Fatal("overflow")
	}
}
func TestActivityFooter(t *testing.T) {
	if !strings.HasPrefix(ansi.Strip(footer(g.Info{Model: "demo"}, 80)), "demo/default") {
		t.Fatal("missing default effort")
	}
	info := g.Info{Model: "demo", Effort: "high", CWD: "/secret", Usage: g.Usage{Input: 1144, Output: 14, Context: 1158}}
	for w := 0; w <= 80; w++ {
		line := ansi.Strip(footer(info, w))
		if ansi.StringWidth(line) > w {
			t.Fatalf("overflow at %d: %q", w, line)
		}
		if w == 80 && (!strings.HasPrefix(line, "demo/high") || strings.Contains(line, "secret") || strings.Contains(line, " sec")) {
			t.Fatal(line)
		}
	}
	m := ui{width: 80, height: 24}
	m.event(g.Event{Kind: "turn.started"})
	for _, kind := range []string{"tool.started", "tool.finished"} {
		if m.event(g.Event{Kind: kind, Text: "secret"}) != "" {
			t.Fatal(kind)
		}
	}
	if !strings.Contains(promptText(&m), " sec") {
		t.Fatal("missing activity")
	}
	out := m.event(g.Event{Kind: "text.delta", Text: "answer"})
	out += m.event(g.Event{Kind: "turn.finished", Text: "completed"})
	if s := ansi.Strip(out); !strings.HasPrefix(s, "answer\n") || !strings.Contains(s, " sec") {
		t.Fatalf("%q", out)
	}
	if strings.Contains(promptText(&m), " sec") {
		t.Fatal("stale activity")
	}
}
func TestFlushCommentBeforeTool(t *testing.T) {
	m := ui{width: 80}
	m.event(g.Event{Kind: "text.delta", Text: "Checking"})
	tool := g.Event{Kind: "tool.started", Text: "secret"}
	if got := ansi.Strip(m.event(tool)); got != "Checking\n" {
		t.Fatalf("comment: %q", got)
	}
	if got := m.event(tool); got != "" {
		t.Fatalf("second tool: %q", got)
	}
	m.event(g.Event{Kind: "text.delta", Text: "Done"})
	if got := ansi.Strip(m.event(g.Event{Kind: "turn.finished", Text: "completed"})); got != "\nDone\n" {
		t.Fatalf("answer: %q", got)
	}
}

func TestInitialPromptRow(t *testing.T) {
	for _, row := range []int{1, 6} {
		m := ui{width: 80, height: 24}
		d := display{bottom: row}
		d.draw(&m, "")
		if got := d.row - m.cursorRow; got != row {
			t.Fatalf("prompt starts at %d, want %d", got, row)
		}
	}
}

func TestTranscriptSpacing(t *testing.T) {
	m := ui{width: 80, height: 24}
	k, err := nextKey(bufio.NewReader(strings.NewReader("\x1b[6;1R")))
	if err != nil || k.reportRow != 6 {
		t.Fatal(k, err)
	}
	d := display{bottom: k.reportRow}
	d.draw(&m, "")
	first := m.event(g.Event{Kind: "input.accepted", Text: "hey"})
	frame := d.draw(&m, first)
	if first != m.userBlock("hey") || !strings.Contains(ansi.Strip(frame), "hey") {
		t.Fatalf("first frame %q", frame)
	}
	var got string
	for _, s := range []string{"\n", "one\n", "\n", "two", "\n\n\n"} {
		got += m.event(g.Event{Kind: "text.delta", Text: s})
	}
	got += m.event(g.Event{Kind: "turn.finished", Text: "completed"})
	got += m.event(g.Event{Kind: "input.accepted", Text: "next"})
	if got != "\none\n\ntwo\n\n"+m.userBlock("next") {
		t.Fatalf("spacing %q", got)
	}
}
