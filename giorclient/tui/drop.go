package tui

import (
	"fmt"
	"strconv"
	"strings"

	g "github.com/ethanhamilthon/gior/giorlib"
)

type dropped struct {
	change g.ContextChange
	err    error
}

// /drop picks a kind, /drop outputs lists live outputs, /drop images [N] keeps the latest N
// and /drop ID... drops the given outputs.
func (m *ui) drop(arg string) (any, error) {
	ctx, agent, id := m.ctx, m.a, m.a.Info().ID
	run := func(f func() (g.ContextChange, error)) any {
		return func() any { c, err := f(); return dropped{c, err} }
	}
	kind, rest, _ := strings.Cut(arg, " ")
	rest = strings.TrimSpace(rest)
	switch kind {
	case "":
		return m.choose("drop", "/drop", []choice{{"images", "images"}, {"outputs", "outputs"}}), nil
	case "outputs", "images":
	default:
		ids := strings.Fields(arg)
		return run(func() (g.ContextChange, error) { return agent.Drop(ctx, id, ids...) }), nil
	}
	s, err := agent.Session(ctx, id)
	if err != nil {
		return nil, err
	}
	if kind == "outputs" {
		var choices []choice
		for n := len(s.Records) - 1; n >= 0; n-- {
			r := s.Records[n]
			if r.Role == "tool" && r.ID != "" && !r.Dropped {
				choices = append(choices, choice{r.ID + " · " + size(len(r.Text)) + " · " + preview(r.Text, 60), r.ID})
			}
		}
		return m.choose("outputs", "/drop", choices), nil
	}
	keep := func(text string) (int, error) {
		text = strings.TrimSpace(text)
		if text == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("expected a non-negative number of images to keep")
		}
		return n, nil
	}
	if rest != "" {
		n, err := keep(rest)
		if err != nil {
			return nil, err
		}
		return run(func() (g.ContextChange, error) { return agent.DropImages(ctx, id, n) }), nil
	}
	count, bytes := 0, 0
	for _, r := range s.Records {
		for _, img := range r.Images {
			if !img.Dropped {
				count++
				bytes += len(img.Data)
			}
		}
	}
	if count == 0 {
		return m.palette().line("No images"), nil
	}
	q := &interaction{ctx, "ask", []any{fmt.Sprintf("%d images, %s. Keep how many latest? (empty = 0)", count, size(bytes))}, make(chan any, 1)}
	m.waiting = append(m.waiting, q)
	return func() any {
		var v any
		select {
		case v = <-q.reply:
		case <-ctx.Done():
			return nil
		}
		text, ok := v.(string)
		if !ok {
			return nil
		}
		n, err := keep(text)
		if err != nil {
			return dropped{err: err}
		}
		c, err := agent.DropImages(ctx, id, n)
		return dropped{c, err}
	}, nil
}

func size(n int) string {
	if n < 1024 {
		return strconv.Itoa(n) + " B"
	}
	if n < 1<<20 {
		return strconv.FormatFloat(float64(n)/1024, 'f', 1, 64) + " KB"
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
}

func preview(s string, width int) string {
	r := []rune(strings.Join(strings.Fields(clean(s)), " "))
	if len(r) > width {
		return string(r[:width-1]) + "…"
	}
	return string(r)
}
