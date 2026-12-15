package tui

import (
	"fmt"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"
)

type mdRenderer struct {
	tokens
	src []byte
}

const bold = "\x1b[1m"

func wrapMD(s string, w int) string {
	rows := wordRows(strings.ReplaceAll(s, "\t", "    "), max(1, w))
	if len(rows) == 1 {
		return rows[0].text
	}
	// Style every physical row independently: table borders and quote
	// prefixes insert resets between continuation lines.
	var b strings.Builder
	active := ""
	for i, row := range rows {
		if i > 0 {
			b.WriteByte('\n')
			b.WriteString(active)
		}
		b.WriteString(row.text)
		s := row.text
		for {
			j := strings.IndexByte(s, '\x1b')
			if j < 0 {
				break
			}
			seq, _, n, _ := ansi.DecodeSequence(s[j:], 0, nil)
			if seq == reset {
				active = ""
			} else {
				active += seq
			}
			s = s[j+n:]
		}
		if active != "" {
			b.WriteString(reset)
		}
	}
	return b.String()
}
func prefixLines(s, prefix, next string) string {
	return prefix + strings.ReplaceAll(s, "\n", "\n"+next)
}
func (r mdRenderer) block(node ast.Node, w int) string {
	w = max(1, w)
	switch n := node.(type) {
	case *ast.Heading:
		style := bold
		if n.Level <= 2 {
			style += r.accent
		}
		return wrapMD(style+r.inlines(n, style)+reset, w)
	case *ast.ThematicBreak:
		return r.subtle + strings.Repeat("─", w) + reset
	case *ast.Blockquote:
		bar := r.subtle + "│ " + reset
		if w < 4 {
			bar = ""
		}
		return prefixLines(r.children(n, w-ansi.StringWidth(bar)), bar, bar)
	case *ast.List:
		var items []string
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			tag := "• "
			if n.IsOrdered() {
				tag = fmt.Sprintf("%d. ", n.Start+len(items))
			}
			indent := len([]rune(tag))
			if w < indent+2 {
				indent = 0
				tag = ""
			}
			items = append(items, prefixLines(r.children(child, w-indent), r.accent+tag+reset, spaces(indent)))
		}
		return strings.Join(items, "\n")
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		lang := ""
		if f, ok := node.(*ast.FencedCodeBlock); ok {
			lang = string(f.Language(r.src))
		}
		code := strings.TrimSuffix(string(n.Lines().Value(r.src)), "\n")
		bar := r.subtle + "│ " + reset
		if w < 4 {
			bar = ""
		}
		body := prefixLines(wrapMD(r.highlight(code, lang), w-ansi.StringWidth(bar)), bar, bar)
		if lang != "" {
			body = wrapMD(r.muted+lang+reset, w) + "\n" + body
		}
		return body
	case *ast.HTMLBlock:
		return wrapMD(strings.TrimSuffix(string(n.Text(r.src)), "\n"), w)
	case *ext.Table:
		return r.table(n, w)
	default:
		return wrapMD(r.inlines(n, ""), w)
	}
}
func (r mdRenderer) children(n ast.Node, w int) string {
	var blocks []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		blocks = append(blocks, r.block(c, w))
	}
	return strings.Join(blocks, "\n")
}
func (r mdRenderer) inlines(parent ast.Node, style string) string {
	var b strings.Builder
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		var tag string
		switch n := c.(type) {
		case *ast.Text:
			value := n.Value(r.src)
			if !n.IsRaw() {
				value = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(value)))
			}
			b.WriteString(clean(string(value)))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte('\n')
			}
			continue
		case *ast.String:
			b.WriteString(clean(string(n.Value)))
			continue
		case *ast.Emphasis:
			tag = "\x1b[3m"
			if n.Level == 2 {
				tag = bold
			}
		case *ext.Strikethrough:
			tag = "\x1b[9m"
		case *ext.TaskCheckBox:
			if n.IsChecked {
				b.WriteString("☑ ")
			} else {
				b.WriteString("☐ ")
			}
			continue
		case *ast.CodeSpan:
			b.WriteString(r.accent)
			for t := n.FirstChild(); t != nil; t = t.NextSibling() {
				b.WriteString(strings.ReplaceAll(string(t.(*ast.Text).Value(r.src)), "\n", " "))
			}
			b.WriteString(reset + style)
			continue
		case *ast.AutoLink:
			b.WriteString("\x1b[4m" + string(n.Label(r.src)) + reset + style)
			continue
		case *ast.Link:
			b.WriteString(linkText(r.inlines(n, style+"\x1b[4m"), string(n.Destination), style))
			continue
		case *ast.Image:
			b.WriteString(linkText(r.inlines(n, style), string(n.Destination), style))
			continue
		case *ast.RawHTML:
			b.Write(n.Segments.Value(r.src))
			continue
		default:
			b.WriteString(r.inlines(n, style))
			continue
		}
		b.WriteString(tag + r.inlines(c, style+tag) + reset + style)
	}
	return b.String()
}
func linkText(label, url, style string) string {
	if label == "" {
		label = url
	}
	s := "\x1b[4m" + label + reset + style
	if url != "" && label != url {
		s += " (" + url + ")"
	}
	return s
}

func (r mdRenderer) highlight(code, lang string) string {
	if lang == "" {
		return code
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return code
	}
	next, err := lexer.Tokenise(nil, code)
	if err != nil {
		return code
	}
	var b strings.Builder
	for t := next(); t != chroma.EOF; t = next() {
		color := ""
		switch {
		case t.Type.InCategory(chroma.Comment):
			color = r.muted
		case t.Type.InCategory(chroma.Keyword), t.Type.InSubCategory(chroma.NameFunction):
			color = r.accent
		case t.Type.InSubCategory(chroma.LiteralString), t.Type.InSubCategory(chroma.LiteralNumber):
			color = r.secondary
		}
		b.WriteString(color)
		b.WriteString(t.Value)
		if color != "" {
			b.WriteString(reset)
		}
	}
	return b.String()
}

// Allocate a fair share to wide columns, keeping short columns compact.
func (r mdRenderer) table(t *ext.Table, w int) string {
	widths := make([]int, len(t.Alignments))
	var rows [][]string
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		cells := make([]string, len(widths))
		i := 0
		for c := row.FirstChild(); c != nil && i < len(widths); c = c.NextSibling() {
			cells[i] = r.inlines(c, "")
			widths[i] = max(2, widths[i], ansi.StringWidth(cells[i]))
			i++
		}
		rows = append(rows, cells)
	}
	room := w - 1 - 3*len(widths)
	if room < 2*len(widths) {
		var lines []string
		for _, row := range rows {
			lines = append(lines, wrapMD(strings.Join(row, " · "), w))
		}
		return strings.Join(lines, "\n")
	}
	for limit := 2; ; limit++ {
		used := 0
		for _, size := range widths {
			used += min(size, limit+1)
		}
		if used > room {
			for i := range widths {
				widths[i] = min(widths[i], limit)
			}
			break
		}
		if limit >= w {
			break
		}
	}
	border := func(left, mid, right string) string {
		var parts []string
		for _, size := range widths {
			parts = append(parts, strings.Repeat("─", size+2))
		}
		return r.subtle + left + strings.Join(parts, mid) + right + reset
	}
	lines := []string{border("┌", "┬", "┐")}
	bar := r.subtle + "│" + reset
	for j, row := range rows {
		cells := make([][]string, len(row))
		height := 1
		for i, s := range row {
			cells[i] = strings.Split(wrapMD(s, widths[i]), "\n")
			height = max(height, len(cells[i]))
		}
		for k := 0; k < height; k++ {
			line := bar
			for i, cell := range cells {
				s := ""
				if k < len(cell) {
					s = cell[k]
				}
				pad := widths[i] - ansi.StringWidth(s)
				left := 0
				switch t.Alignments[i] {
				case ext.AlignRight:
					left = pad
				case ext.AlignCenter:
					left = pad / 2
				}
				if j == 0 {
					s = bold + s + reset
				}
				line += " " + spaces(left) + s + reset + spaces(pad-left) + " " + bar
			}
			lines = append(lines, line)
		}
		if j == 0 {
			lines = append(lines, border("├", "┼", "┤"))
		}
	}
	return strings.Join(append(lines, border("└", "┴", "┘")), "\n")
}
