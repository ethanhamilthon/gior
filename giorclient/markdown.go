package main

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

type markdownBuffer struct {
	data  []byte
	fence string
}

func renderMarkdown(s string, width int) string {
	var b markdownBuffer
	return b.feed(s, width, true)
}

// Parse only the uncommitted suffix. Complete lines, not transport chunks,
// determine when a block can enter the terminal's immutable scrollback.
func (b *markdownBuffer) feed(delta string, width int, final bool) string {
	var out []string
	for delta != "" {
		line, rest, nl := strings.Cut(delta, "\n")
		b.data = append(b.data, line...)
		if !nl {
			break
		}
		b.data = append(b.data, '\n')
		delta = rest
		if s := b.drain(width, false); s != "" {
			out = append(out, s)
		}
	}
	if final {
		if s := b.drain(width, true); s != "" {
			out = append(out, s)
		}
		*b = markdownBuffer{}
	}
	return strings.Join(out, "\n\n")
}

func (b *markdownBuffer) drain(width int, final bool) string {
	if len(b.data) == 0 {
		return ""
	}
	if !final && b.fence != "" {
		// Do not repeatedly parse the body of a long code sample.
		line := b.data[bytes.LastIndexByte(b.data[:len(b.data)-1], '\n')+1:]
		if !strings.HasPrefix(strings.TrimSpace(string(line)), b.fence) {
			return ""
		}
	}
	src := []byte(clean(string(b.data)))
	doc := markdown.Parser().Parse(text.NewReader(src))
	last := doc.LastChild()
	if last == nil {
		if len(bytes.TrimSpace(src)) == 0 {
			b.data = nil
		}
		return ""
	}
	var keep ast.Node
	cut := len(src)
	b.fence = ""
	if !final {
		start := bytes.LastIndexByte(src[:max(0, last.Pos())], '\n') + 1
		blank := len(bytes.TrimSpace(src[bytes.LastIndexByte(src[:len(src)-1], '\n')+1:])) == 0
		done := false
		switch last.(type) {
		case *ast.Heading, *ast.ThematicBreak:
			done = true
		case *ast.Paragraph, *ast.Blockquote, *ext.Table:
			done = blank
		case *ast.FencedCodeBlock:
			// Goldmark includes every body line but excludes both fences.
			// A closing line is therefore past the last content segment.
			lines := last.Lines()
			end := start + bytes.IndexByte(src[start:], '\n') + 1
			if lines.Len() > 0 {
				end = lines.At(lines.Len() - 1).Stop
			}
			done = end < len(src)
			if !done {
				b.fence = string(bytes.TrimLeft(src[start:], " \t")[:3])
			}
		}
		if !done {
			keep = last
			cut = start
			// A GFM table transformed from a paragraph shares its source position.
			for keep.PreviousSibling() != nil && keep.PreviousSibling().Pos() >= cut {
				keep = keep.PreviousSibling()
			}
			if keep == doc.FirstChild() {
				return ""
			}
		}
	}
	r := mdRenderer{src: src}
	var blocks []string
	for n := doc.FirstChild(); n != keep; n = n.NextSibling() {
		if s := r.block(n, max(1, width-1)); s != "" {
			blocks = append(blocks, s)
		}
	}
	b.data = src[cut:]
	return strings.Join(blocks, "\n\n")
}
