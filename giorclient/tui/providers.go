package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	g "github.com/ethanhamilthon/gior/giorlib"
)

type providerMenu struct {
	parent *picker
	item   g.Provider
}

func (m *ui) providers(ps []g.Provider) any {
	all := []choice{{"+ new provider", ""}}
	for _, p := range ps {
		all = append(all, choice{p.Name + "/" + p.Protocol + ": " + p.URL, p.Name})
	}
	m.request++
	return m.choose("providers", "/connect", all)
}
func (m *ui) refreshProviders() any {
	ps, err := m.a.Providers(m.ctx)
	if err != nil {
		return line(err.Error())
	}
	return m.providers(ps)
}
func (m *ui) providerAction(p *picker, value string) any {
	switch p.command {
	case "/connect":
		if value == "" {
			m.form = &providerForm{parent: p}
			m.pick = nil
			return nil
		}
		ps, err := m.a.Providers(m.ctx)
		if err != nil {
			return line(err.Error())
		}
		for _, item := range ps {
			if item.Name == value {
				m.choose("provider", "actions", []choice{{"edit", "edit"}, {"delete", "delete"}})
				m.pick.provider = &providerMenu{p, item}
				return nil
			}
		}
		return m.providers(ps)
	case "actions":
		item := p.provider.item
		if value == "edit" {
			m.form = &providerForm{parent: p, original: item, item: item, field: editor{left: quoteLiteral.Replace(clean(item.Name))}}
			m.pick = nil
		} else {
			m.choose("confirm", "delete", []choice{{"cancel", "cancel"}, {"delete " + item.Name, "delete"}})
			m.pick.provider = &providerMenu{p, item}
		}
	case "delete":
		if value == "cancel" {
			m.pick = p.provider.parent
			return nil
		}
		if err := m.a.DeleteProvider(m.ctx, p.provider.item.Name); err != nil {
			return line(err.Error())
		}
		if ps, e := m.a.Providers(m.ctx); e == nil && len(ps) == 0 {
			return line(welcome)
		}
		return m.refreshProviders()
	}
	return nil
}

type providerForm struct {
	parent         *picker
	original, item g.Provider
	step           int
	field          editor
}

func (f *providerForm) display() editor {
	e := f.field
	label := []string{"Name", "Protocol (chat/responses/messages)", "Base URL", "API key (optional)"}[f.step]
	if f.step == 3 {
		if f.original.Key != "" {
			label = "API key (blank keeps current)"
		}
		e.left = strings.Repeat("*", utf8.RuneCountInString(e.left))
		e.right = strings.Repeat("*", utf8.RuneCountInString(e.right))
	}
	e.left = label + ": " + e.left
	return e
}
func (m *ui) providerKey(k key) any {
	f := m.form
	switch k.name {
	case "esc", "ctrl+c":
		m.pick = f.parent
		m.form = nil
		return nil
	case "ctrl+v":
		text, err := clipboard.ReadAll()
		if err != nil {
			return line(err.Error())
		}
		k = key{text: text}
	case "enter":
		return m.advanceProvider()
	}
	k.text = strings.TrimRight(k.text, "\r\n")
	if strings.ContainsAny(k.text, "\r\n\t") {
		return line("Expected one line")
	}
	f.field.edit(k)
	return nil
}
func (m *ui) advanceProvider() any {
	f := m.form
	value := strings.TrimSpace(f.field.Value())
	if f.step < 3 && value == "" {
		return line("This field is required")
	}
	switch f.step {
	case 0:
		if value != f.original.Name {
			ps, err := m.a.Providers(m.ctx)
			if err != nil {
				return line(err.Error())
			}
			for _, p := range ps {
				if p.Name == value {
					return line("Provider already exists")
				}
			}
		}
		f.item.Name = value
		f.field.SetValue(f.item.Protocol)
	case 1:
		if value != "chat" && value != "messages" && value != "responses" {
			return line("Expected chat, responses or messages")
		}
		f.item.Protocol = value
		f.field.SetValue(f.item.URL)
	case 2:
		f.item.URL = value
		f.field.Reset()
	case 3:
		if value != "" {
			f.item.Key = value
		}
		if err := m.a.SaveProvider(m.ctx, f.item); err != nil {
			f.step = 2
			f.field.SetValue(f.item.URL)
			return line(err.Error())
		}
		m.form = nil
		activate := f.original.Name == "" || m.nextProvider() == f.original.Name && f.item.Name != f.original.Name
		var result any
		var err error
		if activate {
			result, err = m.change(g.Settings{Provider: f.item.Name}, "connected to", f.item.Name)
			if err != nil {
				m.pick = f.parent
				return line(err.Error())
			}
		}
		if f.original.Name != "" && f.original.Name != f.item.Name {
			if err := m.a.DeleteProvider(m.ctx, f.original.Name); err != nil {
				return line(err.Error())
			}
		}
		if result := m.refreshProviders(); result != nil || !activate {
			return result
		}
		return result
	}
	f.step++
	return nil
}
