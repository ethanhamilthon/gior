package tui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	g "github.com/ethanhamilthon/gior/giorlib"
)

func testImage(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestImageOnlyMessageIsHidden(t *testing.T) {
	m := ui{width: 80, height: 24, tracker: new(tracker)}
	m.tracker.info(t.Context(), []any{"image", testImage(t, 30, 10)})
	if got := m.event(g.Event{Kind: "input.accepted"}); got != "" {
		t.Fatalf("image-only message rendered: %q", got)
	}
	if m.tracker.takeImage() != "" {
		t.Fatal("image consumed twice")
	}
	m.tracker.info(t.Context(), []any{"image", testImage(t, 4, 4)})
	m.tracker.info(t.Context(), []any{"reset"})
	if m.tracker.takeImage() != "" {
		t.Fatal("reset keeps images")
	}
}

func TestModelChangeKeepsEffort(t *testing.T) {
	m := ui{tracker: new(tracker)}
	for _, tc := range []struct{ pending, current, set, want string }{
		{"", "high", "", "high"},
		{"low", "high", "", "low"},
		{"low", "high", "max", "max"},
		{"", "", "", ""},
	} {
		m.pending = g.Settings{Effort: tc.pending}
		if got := m.keepEffort(g.Settings{Provider: "p", Effort: tc.set}, tc.current).Effort; got != tc.want {
			t.Fatalf("%+v: got %q", tc, got)
		}
	}
	if got := m.keepEffort(g.Settings{Model: "m"}, "high").Effort; got != "" {
		t.Fatal("same-provider change must not touch effort", got)
	}
}
