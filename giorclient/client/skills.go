package client

import (
	"context"
	"errors"
	g "github.com/ethanhamilthon/gior/giorlib"
	"slices"
	"strings"
	"unicode"
)

type skill struct{ desc, body string }
type registrationKey struct{}

// Stage registrations so failed package initialization cannot leak skills.
func (c *Client) Load(ctx context.Context, name string, modules map[string]string) error {
	pending := map[string]skill{}
	if err := c.Runtime.Load(context.WithValue(ctx, registrationKey{}, pending), name, modules); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range pending {
		c.skills[k] = v
	}
	return nil
}
func (c *Client) skillModule(m g.Module) {
	m["mode"] = func(g.CallContext, []any) (any, error) { return c.Options.Mode, nil }
	m["skill"] = func(cc g.CallContext, args []any) (any, error) {
		pending, _ := cc.Context.Value(registrationKey{}).(map[string]skill)
		if pending == nil || len(args) != 1 {
			return nil, errors.New("expected skill registration during package init")
		}
		s, _ := args[0].(map[string]any)
		name, _ := s["name"].(string)
		desc, d := s["desc"].(string)
		body, b := s["body"].(string)
		if name == "" || !d || !b {
			return nil, errors.New("expected skill name, desc and body")
		}
		pending[name] = skill{desc, body}
		return nil, nil
	}
	m["note"] = func(cc g.CallContext, args []any) (any, error) {
		name := ""
		if len(args) == 1 {
			name, _ = args[0].(string)
		}
		if name == "" || len(name) > 32 || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return nil, errors.New("expected note name: 1-32 bytes without spaces")
		}
		cc.Publish("note", name)
		return nil, nil
	}
	m["read_skill"] = func(cc g.CallContext, args []any) (any, error) {
		if len(args) != 1 {
			return nil, errors.New("expected skill name")
		}
		name, _ := args[0].(string)
		c.mu.Lock()
		s, ok := c.skills[name]
		c.mu.Unlock()
		if !ok {
			return nil, errors.New("unknown skill")
		}
		cc.Publish("skill.read", name)
		return s.body, nil
	}
	m["skills_instruction"] = func(g.CallContext, []any) (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		var lines []string
		for name, s := range c.skills {
			lines = append(lines, name+": "+s.desc)
		}
		slices.Sort(lines)
		return "Available skills:\n" + strings.Join(lines, "\n"), nil
	}
}
