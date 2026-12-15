package giorlib

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestContextDrop(t *testing.T) {
	ctx := t.Context()
	r, err := Open(Options{Database: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	calls := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		select {
		case code := <-calls:
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"id":"call","function":{"name":"lua","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\n", encoded(object{"code": code}))
		default:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\n")
		}
	}))
	defer server.Close()
	if err = r.saveProvider(ctx, provider{Name: "fake", Protocol: "chat", URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	id := r.Draft(Info{Provider: "fake", Model: "fake"})
	legacy := Record{Role: "user", Text: "caption", Images: []Image{{Data: "first-image"}, {Data: "last-image"}}}
	if _, err = r.db.Exec("INSERT INTO history(session,data) VALUES(?,?)", id, encoded(legacy)); err != nil {
		t.Fatal(err)
	}
	run := func(code, kind string, want ...ContextChange) []Record {
		t.Helper()
		calls <- code
		turn, err := r.Turn(ctx, TurnOptions{SessionID: id, Input: Input{Text: "go"}})
		if err != nil {
			t.Fatal(err)
		}
		for ev := range turn.Event() {
			switch ev.Kind {
			case "error":
				t.Fatal(ev.Text)
			case "tool.finished":
				if strings.Contains(ev.Text, "Lua error:") {
					t.Error(ev.Text)
				}
			case "drop", "recover":
				if ev.Kind != kind || len(want) == 0 || ev.Change == nil || *ev.Change != want[0] {
					t.Fatalf("unexpected %s: %+v", ev.Kind, ev.Change)
				}
				want = want[1:]
			}
		}
		if len(want) > 0 {
			t.Fatal("missing events", want)
		}
		snap, err := r.Session(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return snap.Records
	}
	hist := run(`print("original-" .. "output")`, "")
	out := hist[len(hist)-2]
	img := hist[0].Images[0]
	if len(img.ID) != 10 || len(out.ID) != 10 || img.ID == out.ID {
		t.Fatal(img, out)
	}
	hist = run(fmt.Sprintf(`-- Retain the caption and newest image.
drop(%q,%q); drop(%q); drop_images({keep=1})`, out.ID, out.ID, out.ID), "drop", ContextChange{Outputs: 1}, ContextChange{Images: 1})
	if !hist[0].Images[0].Dropped || hist[0].Images[0].Data != img.Data || hist[0].Images[1].Dropped || out.Text != "original-output\n" {
		t.Fatal(hist[0], out)
	}
	for _, p := range []string{"messages", "chat", "responses"} {
		body := encoded(payload(p, Info{}, "", hist, true))
		for _, text := range []string{"caption", "last-image", "-- Retain", fmt.Sprintf(`[dropped, use recover(%q) if you need it]`, out.ID), fmt.Sprintf(`[image dropped, use recover(%q) if you need it]`, img.ID)} {
			if !strings.Contains(body, strings.Trim(encoded(text), `"`)) {
				t.Errorf("%s missing %s", p, text)
			}
		}
		if strings.Contains(body, "original-output") || strings.Contains(body, "first-image") {
			t.Errorf("%s leaked dropped data", p)
		}
	}
	hist = run(fmt.Sprintf(`recover(%q,%q);recover(%q)`, img.ID, out.ID, img.ID), "recover", ContextChange{Images: 1, Outputs: 1})
	body := encoded(payload("chat", Info{}, "", hist, true))
	if !strings.Contains(body, "first-image") || !strings.Contains(body, fmt.Sprintf(`[use drop(\"%s\") to drop this output]\noriginal-output`, out.ID)) {
		t.Fatal("missing restored content")
	}
	run(`drop_images();drop_images()`, "drop", ContextChange{Images: 2})
}
