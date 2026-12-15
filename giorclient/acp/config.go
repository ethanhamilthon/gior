package acp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"net/url"
	"slices"
)

type model struct {
	Provider, ID, Name string
	Context            int
}

//go:embed init.lua
var initLua string

// The request loop serializes configuration commands.
type catalog struct {
	models, limits []model
	efforts        []string
	apply          g.Command
	patch          object
}

func (m model) key() string { return url.PathEscape(m.Provider) + "/" + m.ID }
func (c *catalog) bind(mod g.Module) {
	mod["acp_settings"] = func(cc g.CallContext, a []any) (any, error) {
		if cc.Package != "__builtin-acp-config" {
			return nil, errors.New("reserved callback")
		}
		if len(a) == 0 {
			return c.patch, nil
		}
		for idx, dst := range []any{&c.efforts, &c.models, &c.limits} {
			if idx >= len(a) || a[idx] == nil {
				continue
			}
			data, err := json.Marshal(a[idx])
			if err != nil {
				return nil, err
			}
			if err = json.Unmarshal(data, dst); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
}
func (c *catalog) load(ctx context.Context, cl *client.Client) error {
	err := cl.Load(ctx, "__builtin-acp-config", map[string]string{"init": initLua})
	if err != nil {
		return err
	}
	for _, cmd := range cl.Commands() {
		if cmd.NS == "__builtin" && cmd.Name == "acp-config" {
			c.apply = cmd
			return nil
		}
	}
	return errors.New("missing config command")
}
func (c *catalog) options(i g.Info) []object {
	var out []object
	current := model{Provider: i.Provider, ID: i.Model, Name: i.Model}
	if current.ID == "" && len(c.models) > 0 {
		current = c.models[0]
	}
	if current.ID != "" {
		models := c.models
		if !slices.ContainsFunc(models, func(m model) bool { return m.key() == current.key() }) {
			models = append(slices.Clone(models), current)
		}
		var choices []object
		for _, m := range models {
			choices = append(choices, object{"value": m.key(), "name": m.Provider + " · " + m.Name})
		}
		out = append(out, selectOption("model", "Model", "model", current.key(), choices))
	}
	efforts := []object{}
	for _, e := range c.efforts {
		efforts = append(efforts, object{"value": e, "name": e})
	}
	return append(out, selectOption("effort", "Reasoning effort", "thought_level", effort(i), efforts))
}
func effort(i g.Info) string {
	if i.Effort == "" {
		return "none"
	}
	return i.Effort
}
func selectOption(id, name, category, value string, choices []object) object {
	return object{"type": "select", "id": id, "name": name, "category": category, "currentValue": value, "options": choices}
}
func (c *catalog) set(i g.Info, id, value string) error {
	switch id {
	case "model":
		if (model{Provider: i.Provider, ID: i.Model}).key() == value && i.Model != "" {
			return nil
		}
		for _, m := range c.models {
			if m.key() == value {
				c.patch = object{"provider": m.Provider, "model": m.ID, "effort": effort(i)}
				break
			}
		}
	case "effort":
		if slices.Contains(c.efforts, value) {
			c.patch = object{"effort": value}
		}
	}
	if c.patch == nil {
		return errors.New("invalid configuration option or value")
	}
	defer func() { c.patch = nil }()
	return c.apply.Run(i.ID).Wait()
}
func (c *catalog) usage(i g.Info) object {
	size := 1_000_000
	for _, m := range c.limits {
		if m.Provider == i.Provider && m.ID == i.Model && m.Context > 0 {
			size = m.Context
			break
		}
	}
	return object{"sessionUpdate": "usage_update", "used": i.Usage.Context, "size": size}
}
