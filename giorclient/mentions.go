package main

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Only editor buffers and local history use this framing. Literal delimiters
// are single-element frames. Escaping fields keeps word/line boundaries out.
const (
	anchor     = "\uFFF9"
	separator  = "\uFFFA"
	terminator = "\uFFFB"
)

var quoteLiteral = strings.NewReplacer(anchor, anchor+"0"+terminator, separator, anchor+"1"+terminator, terminator, anchor+"2"+terminator)

func (e *editor) InsertMention(label, path string) {
	e.left += anchor + url.QueryEscape(label) + separator + url.QueryEscape(path) + terminator
}

// frame returns the raw length and the display and submission representations.
func frame(s string, width int) (int, string, string) {
	if !strings.HasPrefix(s, anchor) {
		return 0, "", ""
	}
	body, _, ok := strings.Cut(s[len(anchor):], terminator)
	if !ok || strings.Contains(body, anchor) {
		return 0, "", ""
	}
	n := len(anchor) + len(body) + len(terminator)
	if len(body) == 1 && body[0] >= '0' && body[0] <= '2' {
		literal := string('\uFFF9' + rune(body[0]-'0'))
		return n, literal, literal
	}
	a, b, ok := strings.Cut(body, separator)
	label, err := url.QueryUnescape(a)
	path, err2 := url.QueryUnescape(b)
	if !ok || err != nil || err2 != nil || !filepath.IsAbs(path) || strings.Contains(b, separator) {
		return 0, "", ""
	}
	if strings.IndexFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '"' || r == '\\' }) >= 0 {
		path = strconv.Quote(path)
	}
	text := "@" + inline(clean(label))
	if width > 0 {
		text = ansi.Truncate(text, width, "…")
	}
	return n, accent + text + "\x1b[39m", "@" + path
}

func expandFrames(s string, width int) string {
	if !strings.Contains(s, anchor) {
		return s
	}
	var out strings.Builder
	for {
		i := strings.Index(s, anchor)
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:i])
		s = s[i:]
		n, display, value := frame(s, width)
		switch {
		case n == 0:
			n = len(anchor)
			out.WriteString(anchor)
		case width > 0:
			out.WriteString(display)
		default:
			out.WriteString(value)
		}
		s = s[n:]
	}
}
func previousUnit(s string) int {
	if strings.HasSuffix(s, terminator) {
		if i := strings.LastIndex(s, anchor); i >= 0 {
			if n, _, _ := frame(s[i:], 0); i+n == len(s) {
				return i
			}
		}
	}
	_, n := utf8.DecodeLastRuneInString(s)
	return len(s) - n
}
func nextUnit(s string) int {
	if n, _, _ := frame(s, 0); n > 0 {
		return n
	}
	_, n := utf8.DecodeRuneInString(s)
	return n
}
