package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Cache physical rows so streaming and timer redraws don't reparse the pin.
type panel struct {
	kind, text string
	palette    tokens
	width      int
	rows       []string
	top, count int
}

func (p *panel) view(t tokens, width, room int) []string {
	if width < 1 || room < 1 {
		p.count = 0
		return nil
	}
	if p.width != width || p.palette != t {
		p.width, p.palette = width, t
		p.rows = nil
		if p.kind == "md" {
			if md := t.renderMarkdown(p.text, width); md != "" {
				p.rows = strings.Split(md, "\n")
			}
		} else if p.text != "" {
			p.rows = t.diffRows(p.text, width)
		}
	}
	p.count = min(6, room, len(p.rows))
	p.top = min(p.top, len(p.rows)-p.count)
	return p.rows[p.top : p.top+p.count]
}

func (p *panel) scrollable() bool {
	return p != nil && p.count > 0 && p.count < len(p.rows)
}

func (p *panel) scroll(key string) bool {
	if !p.scrollable() {
		return false
	}
	switch key {
	case "up":
		p.top = max(0, p.top-1)
	case "down":
		p.top = min(len(p.rows)-p.count, p.top+1)
	default:
		return false
	}
	return true
}

func (t tokens) diffRows(text string, width int) []string {
	var rows []string
	text = strings.ReplaceAll(clean(text), "\t", "    ")
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		style := ""
		switch {
		case strings.HasPrefix(line, "@@"):
			style = t.accent
		case strings.HasPrefix(line, "diff "), strings.HasPrefix(line, "index "), strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
			style = t.muted
		case strings.HasPrefix(line, "+"):
			style = t.positive
		case strings.HasPrefix(line, "-"):
			style = t.negative
		}
		for _, row := range strings.Split(ansi.Hardwrap(line, width, true), "\n") {
			rows = append(rows, style+row+reset)
		}
	}
	return rows
}
