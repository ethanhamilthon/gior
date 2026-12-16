package tui

import (
	"context"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strconv"
	"strings"
)

type interaction struct {
	ctx   context.Context
	op    string
	args  []any
	reply chan any
}
type finished struct {
	exec *g.Execution
	err  error
}
type loaded struct{ err error }

func (m *ui) reload(yes *bool) func() any {
	m.loading = true
	return func() any {
		if yes != nil {
			return loaded{m.a.Trust(m.ctx, *yes)}
		}
		return loaded{m.a.Reload(m.ctx)}
	}
}
func commandLabel(c g.Command) string {
	if c.NS == "__builtin" {
		return "/" + c.Name
	}
	return "/" + c.NS + ":" + c.Name
}
func (m *ui) choices() []choice {
	out := append([]choice{}, commands...)
	if m.a != nil {
		for _, cmd := range m.a.Commands() {
			label := commandLabel(cmd)
			found := false
			for _, old := range out {
				if old.label == label {
					found = true
					break
				}
			}
			if !found {
				out = append(out, choice{label, cmd.Desc})
			}
		}
	}
	return out
}
func (m *ui) module() g.Module {
	mod := g.Module{}
	mod["set_tokens"] = func(c g.CallContext, args []any) (any, error) {
		if c.Package != "__builtin-accent" || len(args) != 1 {
			return nil, fmt.Errorf("reserved callback")
		}
		values, _ := args[0].(map[string]any)
		t := resolveTokens(values)
		m.saved.Store(&t)
		return nil, nil
	}
	for _, op := range []string{"accent", "pick", "ask", "render", "notify", "pin", "append_input"} {
		mod[op] = func(c g.CallContext, args []any) (any, error) {
			if len(args) == 0 {
				return nil, fmt.Errorf("%s expects text", op)
			}
			if _, ok := args[0].(string); !ok {
				return nil, fmt.Errorf("expected string")
			}
			if op == "pick" {
				if len(args) < 2 {
					return nil, fmt.Errorf("missing choices")
				}
				if opts, _ := args[1].([]any); len(opts) == 0 {
					return nil, nil
				}
			}
			req := &interaction{c.Context, op, args, make(chan any, 1)}
			select {
			case m.requests <- req:
			case <-c.Context.Done():
				return nil, c.Context.Err()
			case <-m.ctx.Done():
				return nil, m.ctx.Err()
			}
			select {
			case v := <-req.reply:
				return v, nil
			case <-c.Context.Done():
				return nil, c.Context.Err()
			case <-m.ctx.Done():
				return nil, m.ctx.Err()
			}
		}
	}
	return mod
}
func (m *ui) receive(q *interaction) string {
	s := q.args[0].(string)
	switch q.op {
	case "pin":
		m.pin = &panel{kind: s, text: q.args[1].(string)}
		q.reply <- nil
	case "notify":
		q.reply <- nil
		return m.message(m.palette().system(flat(s)))
	case "render":
		q.reply <- nil
		return m.message(m.palette().renderMarkdown(s, m.width))
	case "append_input":
		if m.steering != nil {
			defer m.cancelEditedSteering(m.input)
		}
		var opts map[string]any
		if len(q.args) > 1 {
			opts, _ = q.args[1].(map[string]any)
		}
		name, _ := opts["name"].(string)
		if opts["highlight"] == true && name != "" {
			m.input.InsertMention(name, s)
		} else {
			m.input.InsertString(s)
		}
		q.reply <- nil
	default:
		m.waiting = append(m.waiting, q)
	}
	return ""
}
func (m *ui) nextRequest() <-chan struct{} {
	if m.active != nil {
		return m.active.ctx.Done()
	}
	if m.pick != nil {
		return nil
	}
	for len(m.waiting) > 0 {
		q := m.waiting[0]
		m.waiting = m.waiting[1:]
		if q.ctx.Err() != nil {
			continue
		}
		m.active = q
		m.answer.Reset()
		if q.op == "accent" {
			m.pickAccent()
		} else if q.op == "pick" {
			var all []choice
			for i, v := range q.args[1].([]any) {
				all = append(all, choice{fmt.Sprint(v), strconv.Itoa(i + 1)})
			}
			m.choose(q.args[0].(string), "lua", all)
		}
		return q.ctx.Done()
	}
	return nil
}
func (m *ui) respondWith(v any) { m.active.reply <- v; m.active = nil; m.pick = nil; m.answer.Reset() }
func (m *ui) respond(k key) any {
	switch k.name {
	case "esc", "ctrl+c":
		m.respondWith(nil)
	case "enter":
		if m.pick == nil {
			m.respondWith(m.palette().expandFrames(m.answer.raw(), 0))
		} else if len(m.pick.matches) > 0 {
			v := m.pick.matches[m.pick.index].value
			if m.active.op == "accent" {
				m.respondWith(v)
				return nil
			}
			i, _ := strconv.Atoi(v)
			m.respondWith(i)
		}
	default:
		if m.pick != nil {
			return m.selection(k)
		}
		if strings.HasSuffix(k.name, "+enter") {
			m.answer.InsertString("\n")
		} else {
			m.answer.edit(k)
		}
	}
	return nil
}
