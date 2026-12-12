package giorlib

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
			_, a, ch := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.wire) })
			if err := a.Prompt(t.Context(), "start"); err != nil {
				t.Fatal(err)
			}
			var b strings.Builder
			for {
				select {
				case ev := <-ch:
					if ev.Kind == "text.delta" {
						b.WriteString(ev.Text)
					}
					if ev.Kind == "turn.finished" {
						if (ev.Text == "failed") != tc.failed || b.String() != tc.want {
							t.Fatal(ev, b.String())
						}
						return
					}
				case <-time.After(time.Second * 9):
					t.Fatal("timeout")
				}
			}
		})
	}
}
func TestHelpersAndPluginErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "init.lua"), []byte(`local gior = require("gior"); gior.on('turn.started',function() error('oops') end);gior.repl_function('fail',function() error('plugin failed') end)`), 0600); err != nil {
		t.Fatal(err)
	}
	var h tools
	ctx := t.Context()
	if err := h.init(ctx, dir, Info{CWD: dir}, "", nil); err != nil {
		t.Fatal(err)
	}
	defer h.close()
	h.start(Info{})
	h.enqueue(Info{}, true, Event{Kind: "turn.started"})
	h.enqueue(Info{}, false, Event{Kind: "app.quit"})
	h.owners.Wait()
	h.cancel()
	log, err := os.ReadFile(filepath.Join(dir, "gior.log"))
	if err != nil || !strings.Contains(string(log), "oops") {
		t.Fatal(err, string(log))
	}
	for _, size := range []image.Point{{2800, 1}, {1, 2801}, {2801, 1}} {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("pic%d", size.X)))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewGray(image.Rectangle{Max: size})); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ code, want string }{
		{`view('pic2800')`, ""}, {`view('pic2801')`, "2801x1"}, {`view('pic1')`, "1x2801"},
		{`local b=read('pic2800');write('limit', b..string.rep(' ',2097152-#b));view('limit')`, ""},
		{`write('large',string.rep(' ',2097153));view('large')`, "2 MiB"},
		{`print(docs('grep'))`, "glob"}, {`write('file','a\nb\nc');print(grep('^b$',{path='file',context=1}))`, "file:3:c"},
		{`edit('file','no','yes')`, "unexpected match"}, {`print(read('file',2,1))`, "b\n"}, {`print(sh('printf xyz'))`, `"out":"xyz"`},
		{`fail()`, "plugin failed"}, {`x=123;error({})`, "non-string Lua error"}, {`print(x);return function()end`, "123\n"},
		{`local a={};a.x=a;print(a)`, "table:"}, {`write('pic',string.char(137)..'PNG\r\n\26\n');view('pic')`, "cannot read image dimensions"},
	} {
		r := h.execute(ctx, Call{Arguments: encoded(object{"code": tc.code})})
		if !strings.Contains(r.Text, tc.want) || (tc.want == "") != (len(r.Images) == 1) {
			t.Fatalf("%s => %+v", tc.code, r)
		}
	}
}
func TestTurnRecovery(t *testing.T) {
	o, a, ch := fixture(t, "chat", func(w http.ResponseWriter, r *http.Request) {
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		if strings.Contains(encoded(body), "again") {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n")
			return
		}
		tool(w, "while true do end")
	})
	if err := a.Prompt(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}
	wait(t, ch, "tool.started")
	if err := a.Prompt(t.Context(), "pending"); err != nil {
		t.Fatal(err)
	}
	a.Stop()
	wait(t, ch, "input.rejected")
	wait(t, ch, "turn.finished")
	if err := a.Prompt(t.Context(), "again"); err != nil {
		t.Fatal(err)
	}
	wait(t, ch, "turn.finished")
	s, err := GetSession(t.Context(), o.Home, a.Info().ID)
	if err != nil || len(s.Records) != 5 || s.Records[2].Role != "tool" || s.Records[4].Text != "ok" {
		t.Fatal(s, err)
	}
}

func BenchmarkLua(b *testing.B) {
	var h tools
	dir := b.TempDir()
	if err := h.init(b.Context(), dir, Info{CWD: dir}, "", nil); err != nil {
		b.Fatal(err)
	}
	defer h.close()
	c := Call{Arguments: `{"code":"print(6*7)"}`}
	b.ReportAllocs()
	for b.Loop() {
		h.execute(b.Context(), c)
	}
}
func BenchmarkResume(b *testing.B) {
	o := Options{Home: b.TempDir()}
	a, _, err := Start(b.Context(), o)
	if err != nil {
		b.Fatal(err)
	}
	o.ID = a.Info().ID
	a.Close()
	b.ReportAllocs()
	for b.Loop() {
		a, _, err = Start(b.Context(), o)
		if err != nil {
			b.Fatal(err)
		}
		a.Close()
	}
}
func TestLiteralKeys(t *testing.T) {
	t.Setenv("DEMO", "not-the-key")
	for _, proto := range []string{"chat", "responses", "messages"} {
		for _, key := range []string{"DEMO", "$DEMO", "123456", ""} {
			var p Provider
			if err := json.Unmarshal([]byte(encoded(object{"KeyEnv": key})), &p); err != nil || p.Key != key {
				t.Fatal("legacy key")
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				header, want := "Authorization", "Bearer "+key
				if proto == "messages" {
					header, want = "x-api-key", key
				}
				if key == "" {
					want = ""
				}
				if r.Header.Get(header) != want {
					t.Error("incorrect header")
				}
				fmt.Fprint(w, `{"data":[]}`)
			}))
			p.URL = srv.URL
			p.Protocol = proto
			_, err := Models(t.Context(), p)
			srv.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
