package main

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

var commands = []choice{{"/connect", "choose or add a provider"}, {"/model", "switch model"}, {"/effort", "reasoning effort"}, {"/new", "start a new session"}, {"/resume", "resume a saved session"}, {"/rename", "rename the current session"}, {"/quit", "exit"}, {"/plugins", "list plugins"}, {"/pick", "pick a file"}, {"/copy", "copy the last answer"}, {"/help", "show shortcuts"}}

func (m *ui) slash() *picker {
	s := m.input.Value()
	if !strings.HasPrefix(s, "/") || strings.Contains(s[1:], "/") || strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return nil
	}
	p := &picker{title: "Commands", command: "/"}
	for _, c := range commands {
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
func (m *ui) complete(k key) bool {
	p := m.slash()
	if p == nil {
		return false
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
		m.input.SetValue(p.matches[p.index].label + " ")
		m.selected = 0
	case "esc":
		m.input.Reset()
		m.selected = 0
	case "enter":
		if m.input.Value() != p.matches[0].label {
			m.input.SetValue(p.matches[p.index].label)
		}
		m.selected = 0
		return false
	default:
		m.selected = 0
		return false
	}
	return true
}

type editor struct{ left, right string }

func (e editor) Value() string      { return e.left + e.right }
func (e *editor) Reset()            { *e = editor{} }
func (e *editor) SetValue(s string) { e.Reset(); e.InsertString(s) }
func (e *editor) InsertString(s string) {
	e.left += clean(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
}
func (e *editor) edit(k key) {
	l, r := []rune(e.left), []rune(e.right)
	switch k.name {
	case "left", "backspace":
		if len(l) > 0 {
			if k.name == "left" {
				e.right = string(l[len(l)-1]) + e.right
			}
			e.left = string(l[:len(l)-1])
		}
	case "right", "delete", "ctrl+d":
		if len(r) > 0 {
			if k.name == "right" {
				e.left += string(r[0])
			}
			e.right = string(r[1:])
		}
	case "home":
		e.move(strings.LastIndexByte(e.left, '\n') + 1)
	case "end":
		line, _, _ := strings.Cut(e.right, "\n")
		e.move(len(e.left) + len(line))
	case "ctrl+u":
		e.left = ""
	case "ctrl+k":
		e.right = ""
	case "ctrl+w":
		s := strings.TrimRightFunc(e.left, unicode.IsSpace)
		e.left = s[:strings.LastIndexAny(s, " \t\n")+1]
	default:
		e.InsertString(k.text)
	}
}
func (e *editor) move(i int) {
	s := e.Value()
	e.left, e.right = s[:i], s[i:]
}

type inputRow struct {
	start int
	text  string
}

// Byte offsets stay aligned with the draft: tabs occupy one cell.
func (e editor) rows(width int) ([]inputRow, int, int) {
	s := strings.ReplaceAll(e.Value(), "\t", " ")
	rows := wordRows(s, width)
	last := rows[len(rows)-1]
	if ansi.StringWidth(last.text) >= width {
		rows = append(rows, inputRow{len(s), ""})
	}
	current := len(rows) - 1
	for current > 0 && rows[current].start > len(e.left) {
		current--
	}
	return rows, current, ansi.StringWidth(s[rows[current].start:len(e.left)])
}

// Keep source offsets for cursor motion. Only discard the whitespace used
// as a break; indentation and explicit newlines are part of the content.
func wordRows(s string, width int) []inputRow {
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
		cluster, w := ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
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
	rows, i, col := e.rows(width)
	if len(rows) == 1 {
		return false
	}
	j := i + delta
	if j >= 0 && j < len(rows) {
		row := rows[j]
		if j+1 < len(rows) && row.start+len(row.text) == rows[j+1].start {
			col = min(col, max(0, ansi.StringWidth(row.text)-1))
		}
		n := len(ansi.Truncate(row.text, col, ""))
		e.move(row.start + n)
	}
	return true
}
