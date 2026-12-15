package tui

import (
	"strings"

	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Frames survive submission and replay. Escape only reserved delimiters.
const (
	anchor     = "\uFFF9"
	separator  = "\uFFFA"
	terminator = "\uFFFB"
)

var quoteLiteral = strings.NewReplacer(anchor, anchor+"0"+terminator, separator, anchor+"1"+terminator, terminator, anchor+"2"+terminator)

var quoteField = strings.NewReplacer(anchor, "\uFFF00", separator, "\uFFF01", terminator, "\uFFF02", "\uFFF0", "\uFFF03")
var unquoteField = strings.NewReplacer("\uFFF00", anchor, "\uFFF01", separator, "\uFFF02", terminator, "\uFFF03", "\uFFF0")

func (e *editor) InsertMention(label, text string) {
	e.left += anchor + quoteField.Replace(label) + separator + quoteField.Replace(text) + terminator
}

// frame returns the raw length and the display and submission representations.
func (t tokens) frame(s string, width int) (int, string, string) {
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
	if !ok || strings.Contains(b, separator) {
		return 0, "", ""
	}
	label, path := unquoteField.Replace(a), unquoteField.Replace(b)
	text := "@" + inline(clean(label))
	if width > 0 {
		text = ansi.Truncate(text, width, "…")
	}
	return n, t.accent + text + "\x1b[39m", path
}

func (t tokens) expandFrames(s string, width int) string {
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
		n, display, value := t.frame(s, width)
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
			if n, _, _ := defaults.frame(s[i:], 0); i+n == len(s) {
				return i
			}
		}
	}
	_, n := utf8.DecodeLastRuneInString(s)
	return len(s) - n
}
func nextUnit(s string) int {
	if n, _, _ := defaults.frame(s, 0); n > 0 {
		return n
	}
	_, n := utf8.DecodeRuneInString(s)
	return n
}
