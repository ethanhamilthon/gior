package tui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
)

func testImage(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 80, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestKittyDetection(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}
	for _, tc := range []struct {
		env  func(string) string
		want bool
	}{
		{env("TERM", "xterm-256color"), false},
		{env("TERM", "xterm-kitty"), true},
		{env("TERM", "xterm-ghostty"), true},
		{env("TERM_PROGRAM", "WezTerm"), true},
		{env("TERM_PROGRAM", "herdr"), false},
		{env("TERM_PROGRAM", "herdr", "GIOR_IMAGES", "kitty"), true},
		{env("TERM", "xterm-kitty", "GIOR_IMAGES", "off"), false},
	} {
		if got := kittySupported(tc.env); got != tc.want {
			t.Fatal(tc.want, got)
		}
	}
}

func TestImageCellsKeepAspect(t *testing.T) {
	cols, rows := imageCells(3000, 1422, 10, 20, 76, 8)
	if rows != 8 || cols != 34 {
		t.Fatal(cols, rows)
	}
	if cols, rows = imageCells(3000, 100, 10, 20, 40, 8); cols != 40 || rows != 1 {
		t.Fatal(cols, rows)
	}
	if cols, rows = imageCells(20, 20, 10, 20, 76, 8); cols != 2 || rows != 1 {
		t.Fatal("small images must not be upscaled", cols, rows)
	}
}

func TestImageBlockKitty(t *testing.T) {
	m := ui{width: 80, height: 40, kitty: true}
	block := m.imageBlock(testImage(t, 400, 200))
	if !strings.HasPrefix(block, fieldBG) || !strings.HasSuffix(block, "\n") {
		t.Fatal(block[:20])
	}
	if !strings.Contains(block, "\x1b_Ga=T,f=100,q=2,C=1,") || !strings.Contains(block, "\x1b\\") {
		t.Fatal("no kitty transmission")
	}
	if m.imageBlock("!!!") == "" || !strings.Contains(ansi.Strip(m.imageBlock("!!!")), "[image: unreadable]") {
		t.Fatal("bad data must not break the transcript")
	}
	// Payload must not shift the layout estimate used to scroll the transcript.
	plain := strings.Count(block, "\n")
	if got := strings.Count(ansi.Hardwrap(block, m.width, true), "\n"); got != plain {
		t.Fatalf("hardwrap changed newline count: %d != %d", got, plain)
	}
}

func TestImageBlockFallback(t *testing.T) {
	m := ui{width: 80, height: 24}
	got := ansi.Strip(m.imageBlock(testImage(t, 30, 10)))
	if !strings.Contains(got, "[image png 30x10]") || strings.Contains(got, "\x1b") {
		t.Fatal(got)
	}
}

func TestSendImageShowsImageNotEmptyBlock(t *testing.T) {
	m := ui{width: 80, height: 24, tracker: new(tracker)}
	m.tracker.info(t.Context(), []any{"image", testImage(t, 30, 10)})
	got := ansi.Strip(m.event(g.Event{Kind: "input.accepted"}))
	if !strings.Contains(got, "[image png 30x10]") {
		t.Fatal(got)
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
