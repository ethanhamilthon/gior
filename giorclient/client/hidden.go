package client

import "strings"

// Client-generated input is wrapped in these markers. The model receives the
// text unchanged; clients may hide the wrapped spans from the transcript.
const (
	HiddenStart = "<gior-hidden>"
	HiddenEnd   = "</gior-hidden>"
)

func Hidden(text string) string { return HiddenStart + text + HiddenEnd }

// Visible removes wrapped spans. An unterminated span hides the rest of the
// text, so a truncated notice never leaks into the transcript.
func Visible(text string) string {
	if !strings.Contains(text, HiddenStart) {
		return text
	}
	var b strings.Builder
	for {
		i := strings.Index(text, HiddenStart)
		if i < 0 {
			b.WriteString(text)
			break
		}
		b.WriteString(text[:i])
		rest := text[i+len(HiddenStart):]
		j := strings.Index(rest, HiddenEnd)
		if j < 0 {
			break
		}
		text = rest[j+len(HiddenEnd):]
	}
	// Merged inputs keep separators around removed spans.
	return strings.TrimSpace(b.String())
}
