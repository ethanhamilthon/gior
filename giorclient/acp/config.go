package acp

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"net/url"
	"slices"
)

// The request loop owns the catalog and serializes config changes. The Lua
// command applies them via the same session API used by interactive commands.
type model struct {
	Provider, ID, Name string
	Context            int
}
type catalog struct {
	models  []model
	efforts []string
	apply   g.Command
	patch   object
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
		data, err := json.Marshal(a[0])
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &c.efforts); err != nil {
			return nil, err
		}
		if len(a) > 1 {
			data, err = json.Marshal(a[1])
			if err == nil {
				err = json.Unmarshal(data, &c.models)
			}
		}
		return nil, err
	}
}
func (c *catalog) load(ctx context.Context, cl *client.Client) error {
	err := cl.Load(ctx, "__builtin-acp-config", map[string]string{"init": `
local shared=require('__builtin-client')
local g,client=require('gior'),require('client')
local models=shared.models()
client.acp_settings(shared.efforts,#models>0 and models or nil)
g.command(function() g.session.update(client.acp_settings()) end,
          {ns='__builtin',name='acp-config',desc='Apply ACP session settings'})`})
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
