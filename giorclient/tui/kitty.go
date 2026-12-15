package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/sys/unix"
	"os"
)

// kittySupported reports whether the terminal can draw images itself.
// GIOR_IMAGES=kitty or GIOR_IMAGES=off overrides detection.
func kittySupported(env func(string) string) bool {
	switch env("GIOR_IMAGES") {
	case "kitty", "1", "on":
		return true
	case "off", "0", "none":
		return false
	}
	if env("KITTY_WINDOW_ID") != "" {
		return true
	}
	term := env("TERM")
	if strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") {
		return true
	}
	switch strings.ToLower(env("TERM_PROGRAM")) {
	case "kitty", "ghostty", "wezterm":
		return true
	}
	return false
}

// cellSize returns the terminal cell size in pixels, or a 1:2 guess.
func cellSize() (w, h int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err == nil && ws.Col > 0 && ws.Row > 0 && ws.Xpixel > 0 && ws.Ypixel > 0 {
		return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
	}
	return 10, 20
}

// imageBlock renders an image on the same background as a user message.
// Without kitty graphics it falls back to a one-line description.
func (m *ui) imageBlock(data string) string {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return m.userBlock("[image: unreadable]")
	}
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return m.userBlock("[image: unreadable]")
	}
	b := img.Bounds()
	if !m.kitty {
		return m.userBlock(fmt.Sprintf("[image %s %dx%d]", format, b.Dx(), b.Dy()))
	}
	cw, ch := cellSize()
	cols, rows := imageCells(b.Dx(), b.Dy(), cw, ch, m.width-4, max(4, min(16, m.height/3)))
	payload, err := kittyPNG(img, raw, format, cols*cw, rows*ch)
	if err != nil {
		return m.userBlock(fmt.Sprintf("[image %s %dx%d]", format, b.Dx(), b.Dy()))
	}
	w := max(0, m.width-1)
	blank := fieldBG + spaces(w) + reset
	lines := []string{blank}
	for i := 0; i < rows; i++ {
		lines = append(lines, blank)
	}
	lines = append(lines, blank)
	// The cursor ends on the bottom padding row: go up to the first image row,
	// draw at column 2, then come back so the transcript continues below the block.
	place := fmt.Sprintf("\x1b[%dA\r\x1b[2C%s\x1b[%dB", rows, kittySequence(payload, cols, rows), rows)
	return strings.Join(lines, "\n") + place + "\n"
}

// imageCells fits an image into the cell box without distorting it or upscaling it.
func imageCells(w, h, cw, ch, maxCols, maxRows int) (cols, rows int) {
	maxCols = max(1, maxCols)
	maxRows = max(1, min(maxRows, (h+ch-1)/ch))
	maxCols = min(maxCols, max(1, (w+cw-1)/cw))
	rows = maxRows
	cols = max(1, (rows*ch*w+h*cw/2)/(h*cw))
	if cols > maxCols {
		cols = maxCols
		rows = max(1, (cols*cw*h+w*ch/2)/(w*ch))
	}
	return min(cols, maxCols), min(rows, maxRows)
}

// kittyPNG returns PNG bytes no larger than needed for the target pixel box.
func kittyPNG(img image.Image, raw []byte, format string, boxW, boxH int) ([]byte, error) {
	b := img.Bounds()
	if format == "png" && b.Dx() <= 2*boxW && b.Dy() <= 2*boxH {
		return raw, nil
	}
	if b.Dx() > 2*boxW || b.Dy() > 2*boxH {
		scale := min(float64(2*boxW)/float64(b.Dx()), float64(2*boxH)/float64(b.Dy()))
		w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
		img = dst
	}
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
}

// kittySequence transmits and places a PNG without moving the cursor (C=1).
// q=2 silences terminal replies, which would otherwise arrive as keystrokes.
func kittySequence(pngData []byte, cols, rows int) string {
	enc := base64.StdEncoding.EncodeToString(pngData)
	var b strings.Builder
	for first := true; len(enc) > 0; first = false {
		n := min(4096, len(enc))
		more := 0
		if n < len(enc) {
			more = 1
		}
		if first {
			fmt.Fprintf(&b, "\x1b_Ga=T,f=100,q=2,C=1,c=%d,r=%d,m=%d;", cols, rows, more)
		} else {
			fmt.Fprintf(&b, "\x1b_Gq=2,m=%d;", more)
		}
		b.WriteString(enc[:n])
		b.WriteString("\x1b\\")
		enc = enc[n:]
	}
	return b.String()
}
