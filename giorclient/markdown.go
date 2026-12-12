package main

import (
	"bytes"
	"strings"

	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

type markdownBuffer struct {
	data       []byte
	fence      string
	plainFence bool
	continued  bool // next output belongs to the same block
	nextItem   int
	quoteBreak bool
}

func renderMarkdown(s string, width int) string {
	var b markdownBuffer
	return b.feed(s, width, true)
}

// Parse only the uncommitted suffix. Complete lines, not transport chunks,
// determine when a block can enter the terminal's immutable scrollback.
func (b *markdownBuffer) feed(delta string, width int, final bool) string {
	s, _ := b.fragments(delta, width, final)
	return s
}

// A closing fence can consume input without printing anything. Report
// continuity of the first visible fragment, not the first input line.
func (b *markdownBuffer) fragments(delta string, width int, final bool) (string, bool) {
	var out strings.Builder
	var firstSame bool
	drain := func(final bool) {
		if b.quoteBreak {
			// An explicit quoted blank may be followed by another quoted
			// paragraph, a different block, or more quoted blanks.
			line := clean(string(b.data))
			marker := strings.TrimLeft(line, " ")
			b.continued = len(line)-len(marker) <= 3 && strings.HasPrefix(marker, ">")
			if b.continued && strings.TrimRight(marker, " \t\n") == ">" {
				b.data = nil
				return
			}
			b.quoteBreak = false
		}
		same := b.continued
		if s := b.drain(width, final); s != "" {
			if out.Len() == 0 {
				firstSame = same
			} else {
				out.WriteByte('\n')
				if !same {
					out.WriteByte('\n')
				}
			}
			out.WriteString(s)
		}
	}
	for delta != "" {
		line, rest, nl := strings.Cut(delta, "\n")
		b.data = append(b.data, line...)
		if !nl {
			break
		}
		b.data = append(b.data, '\n')
		delta = rest
		drain(false)
	}
	if final {
		drain(true)
		*b = markdownBuffer{}
	}
	return out.String(), firstSame
}

func (b *markdownBuffer) drain(width int, final bool) string {
	if len(b.data) == 0 {
		return ""
	}
	if b.plainFence {
		return b.codeLine(width, final)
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
	if list, ok := doc.FirstChild().(*ast.List); ok && list.IsOrdered() && b.nextItem > 0 {
		list.Start = b.nextItem
	}
	var keep ast.Node
	nextItem := 0
	cut := len(src)
	b.fence = ""
	if !final {
		start := bytes.LastIndexByte(src[:max(0, last.Pos())], '\n') + 1
		blank := len(bytes.TrimSpace(src[bytes.LastIndexByte(src[:len(src)-1], '\n')+1:])) == 0
		done := false
		switch n := last.(type) {
		case *ast.List:
			// Keep only the open sibling. Goldmark has already distinguished
			// continuations and nested lists from genuine top-level items.
			if n.ChildCount() > 1 {
				child := n.LastChild()
				cut = bytes.LastIndexByte(src[:child.Pos()], '\n') + 1
				n.RemoveChild(n, child)
				nextItem = n.Start + n.ChildCount()
				done = true
			}
		case *ast.Heading, *ast.ThematicBreak:
			done = true
		case *ast.Blockquote:
			done = blank
			if _, ok := n.FirstChild().(*ast.Paragraph); ok && n.ChildCount() == 1 {
				line := src[bytes.LastIndexByte(src[:len(src)-1], '\n')+1:]
				if string(bytes.Trim(line, " \t\n")) == ">" {
					done = true
					b.quoteBreak = true
				}
			}
		case *ast.Paragraph, *ext.Table:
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
				lang := string(n.Language(src))
				lexer := lexers.Get(lang)
				// Chroma cannot resume arbitrary multiline tokens across lines.
				b.plainFence = width >= 5 && (lang == "" || lexer == nil || lexer.Config().Name == "plaintext")
				if !b.plainFence {
					b.fence = string(bytes.TrimLeft(src[start:], " \t")[:3])
				}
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
	b.continued = nextItem > 0
	b.nextItem = nextItem
	b.data = src[cut:]
	return strings.Join(blocks, "\n\n")
}

// Retain only the opener. Let Goldmark handle indentation, tabs and
// matching fences exactly as it does for the full document.
func (b *markdownBuffer) codeLine(width int, final bool) string {
	src := []byte(clean(string(b.data)))
	end := bytes.IndexByte(src, '\n') + 1
	if final && len(src) == end && b.continued {
		return ""
	}
	doc := markdown.Parser().Parse(text.NewReader(src))
	code := doc.FirstChild().(*ast.FencedCodeBlock)
	first := !b.continued
	if code.Lines().Len() == 0 {
		*b = markdownBuffer{}
		if !first {
			return ""
		}
	} else {
		b.data = src[:end]
		b.continued = true
		if !first {
			code.Info = nil
		}
	}
	return (mdRenderer{src: src}).block(code, max(1, width-1))
}
