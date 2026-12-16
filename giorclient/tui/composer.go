package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

var commands = []choice{{"/new", "start a new session"}, {"/resume", "resume a saved session"}, {"/reload", "reload packages"}, {"/stop", "stop the turn and background tasks"}, {"/drop", "drop tool outputs or images from the context"}, {"/quit", "exit"}}

func (m *ui) isCommand(text string) bool {
	name, _, _ := strings.Cut(text, " ")
	for _, c := range m.choices() {
		if c.label == name {
			return true
		}
	}
	return false
}

func (e editor) slashToken() string {
	i := strings.LastIndexByte(e.left, '/')
	if i < 0 {
		return ""
	}
	if i > 0 {
		prev, _ := utf8.DecodeLastRuneInString(e.left[:i])
		if !unicode.IsSpace(prev) {
			return ""
		}
	}
	s := e.left[i:]
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return ""
	}
	return s
}

func (m *ui) slash() *picker {
	s := m.input.slashToken()
	if s == "" {
		return nil
	}
	p := &picker{title: "Commands", command: "/"}
	for _, c := range m.choices() {
		if strings.HasPrefix(c.label, strings.ToLower(s)) {
			p.matches = append(p.matches, c)
		}
	}
	if len(p.matches) == 0 {
		return nil
	}
	p.index = min(m.selected, len(p.matches)-1)
	return p
}
func (p *picker) move(delta int) {
	if n := len(p.matches); n > 0 {
		p.index = (p.index + delta + n) % n
	}
}
func (m *ui) complete(k key) (string, bool) {
	p := m.slash()
	if p == nil {
		return "", false
	}
	switch k.name {
	case "up", "down":
		d := 1
		if k.name == "up" {
			d = -1
		}
		p.move(d)
		m.selected = p.index
	case "tab":
		return "", true
	case "esc":
		m.input.left = strings.TrimSuffix(m.input.left, m.input.slashToken())
		m.selected = 0
	case "enter":
		m.selected = 0
		return p.matches[p.index].label, false
	default:
		m.selected = 0
		return "", false
	}
	return "", true
}

type editor struct{ left, right string }

func (e editor) raw() string { return e.left + e.right }
func (e *editor) Reset()     { *e = editor{} }

func (e *editor) InsertString(s string) {
	s = clean(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
	e.left += quoteLiteral.Replace(s)
}
func (e *editor) edit(k key) {
	switch k.name {
	case "left", "backspace":
		i := previousUnit(e.left)
		if k.name == "left" {
			e.right = e.left[i:] + e.right
		}
		e.left = e.left[:i]
	case "right", "delete", "ctrl+d":
		i := nextUnit(e.right)
		if k.name == "right" {
			e.left += e.right[:i]
		}
		e.right = e.right[i:]
	case "home":
		for e.left != "" && !strings.HasSuffix(e.left, "\n") {
			e.edit(key{name: "left"})
		}
	case "end":
		for e.right != "" && !strings.HasPrefix(e.right, "\n") {
			e.edit(key{name: "right"})
		}
	case "ctrl+u":
		e.left = ""
	case "ctrl+k":
		e.right = ""
	case "ctrl+w":
		for e.left != "" && strings.TrimSpace(e.left[previousUnit(e.left):]) == "" {
			e.edit(key{name: "backspace"})
		}
		for e.left != "" && strings.TrimSpace(e.left[previousUnit(e.left):]) != "" {
			e.edit(key{name: "backspace"})
		}
	default:
		e.InsertString(k.text)
	}
}
func (e *editor) move(i int) {
	s := e.raw()
	e.left, e.right = s[:i], s[i:]
}

type inputRow struct {
	start int
	text  string
}

// Byte offsets stay aligned with the draft: tabs occupy one cell.
func (e editor) rows(width int, t tokens) ([]inputRow, int, int) {
	s := strings.ReplaceAll(e.raw(), "\t", " ")
	rows := wrapRows(s, width, true)
	for i := range rows {
		rows[i].text = t.expandFrames(rows[i].text, width)
	}
	last := rows[len(rows)-1]
	if ansi.StringWidth(last.text) >= width {
		rows = append(rows, inputRow{len(s), ""})
	}
	current := len(rows) - 1
	for current > 0 && rows[current].start > len(e.left) {
		current--
	}
	return rows, current, ansi.StringWidth(t.expandFrames(s[rows[current].start:len(e.left)], width))
}

// Keep source offsets for cursor motion. Only discard the whitespace used
// as a break; indentation and explicit newlines are part of the content.
func wordRows(s string, width int) []inputRow { return wrapRows(s, width, false) }
func draftCluster(s string, width int) (string, int) {
	if n, label, _ := defaults.frame(s, width); n > 0 {
		return s[:n], ansi.StringWidth(label)
	}
	return ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
}
func wrapRows(s string, width int, draft bool) []inputRow {
	var rows []inputRow
	start, col, split, after := 0, 0, -1, 0
	hasWord := false
	push := func(end, next int) {
		rows = append(rows, inputRow{start, s[start:end]})
		start, col, split, hasWord = next, 0, -1, false
	}
	for i := 0; i < len(s); {
		if s[i] == '\n' {
			push(i, i+1)
			i++
			continue
		}
		if s[i] == '\x1b' {
			_, _, n, _ := ansi.DecodeSequence(s[i:], 0, nil)
			i += n
			continue
		}
		var cluster string
		var w int
		if draft {
			cluster, w = draftCluster(s[i:], width)
		} else {
			cluster, w = ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
		}
		space := strings.TrimSpace(cluster) == ""
		if space && hasWord {
			split, after = i, i+len(cluster)
		}
		if col > 0 && col+w > width {
			if split > start {
				push(split, after)
				i = start
				continue
			}
			push(i, i)
		}
		hasWord = hasWord || !space
		col += w
		i += len(cluster)
	}
	return append(rows, inputRow{start, s[start:]})
}

func (e *editor) vertical(width, delta int) bool {
	rows, i, col := e.rows(width, defaults)
	if len(rows) == 1 {
		return false
	}
	j := i + delta
	if j >= 0 && j < len(rows) {
		row := rows[j]
		end := len(e.raw())
		if j+1 < len(rows) {
			end = rows[j+1].start
		}
		raw := strings.ReplaceAll(e.raw()[row.start:end], "\t", " ")
		n := 0
		for n < len(raw) && raw[n] != '\n' {
			unit, w := draftCluster(raw[n:], width)
			if w > col || (n+len(unit) == len(raw) && j+1 < len(rows)) {
				break
			}
			n += len(unit)
			col -= w
		}
		e.move(row.start + n)
	}
	return true
}
