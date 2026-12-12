package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/atotto/clipboard"
	g "github.com/ethanhamilthon/gior/giorlib"
	"maps"
	"strings"
	"time"
	"unicode"
)

const help = `/connect add NAME chat|responses|messages BASE_URL [KEY]
/connect [NAME] · /model [ID] · /effort LEVEL · /rename TITLE
/new · /resume [ID] · /plugins · /pick · /quit
@ files · /copy last answer · Ctrl+V paste · ↑↓ history
Enter send or steer · Shift+Enter or Alt+Enter newline · Esc stop · Ctrl+D quit`

type ui struct {
	provisional                      strings.Builder
	streaming                        bool
	reportedError                    bool
	reasoning                        []rune
	writingAfter                     int // Last helper operation seen when assistant text arrived.
	tracker                          *tracker
	steering                         string
	awaitingFirst                    bool
	selected                         int
	ctx                              context.Context
	home                             string
	a                                *g.Agent
	events                           <-chan g.Event
	input                            editor
	initial, last, draft             string
	live                             strings.Builder
	markdown                         markdownBuffer
	hasMessage                       bool
	width, height, cursorRow, cursor int
	history                          []string
	pick                             *picker
	request                          uint64
	busy                             bool
	started                          time.Time
}
type quit struct{}
type modelList struct {
	token uint64
	ids   []string
	err   error
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
func notice(action, value string) string {
	return system(strings.TrimSpace(action + " " + flat(value)))
}
func (m *ui) change(settings g.Settings, action, value string) (any, error) {
	if err := m.a.Update(m.ctx, settings); err != nil {
		return nil, err
	}
	if settings.Model != "" {
		value = m.a.Info().Model
	}
	return notice(action, value), nil
}
func system(s string) string {
	for strings.HasPrefix(s, "# ") {
		s = strings.TrimPrefix(s, "# ")
	}
	return accent + "# " + s + reset
}
func line(s string) any { return system(flat(s)) }
func newUI(ctx context.Context, o g.Options) (*ui, error) {
	m := &ui{ctx: ctx, home: o.Home, width: 80, height: 24}
	m.size()
	if err := m.start(o); err != nil {
		return nil, err
	}
	return m, nil
}
func (m *ui) start(o g.Options) error {
	if m.busy {
		return g.ErrBusy
	}
	var log strings.Builder
	if o.ID != "" {
		s, err := g.GetSession(m.ctx, m.home, o.ID)
		if err != nil {
			return err
		}
		for _, r := range s.Records {
			switch r.Role {
			case "user":
				log.WriteString("\n" + m.userBlock(r.Text))
			case "assistant":
				if s := renderMarkdown(r.Text, m.width); s != "" {
					fmt.Fprintf(&log, "\n%s\n", s)
				}
			}
		}
	}
	track := new(tracker)
	o.Package = maps.Clone(o.Package)
	if o.Package == nil {
		o.Package = g.LuaPackage{}
	}
	o.Package["info"] = track.info
	var commandHelp strings.Builder
	for _, c := range commands {
		fmt.Fprintf(&commandHelp, "%s: %s\n", c.label, c.value)
	}
	o.Lua = fmt.Sprintf("require('gior').docs('commands',%q)\n", commandHelp.String()) + "do\n" + activityLua + "\nend\n" + o.Lua
	a, ch, err := g.Start(m.ctx, o)
	if err != nil {
		return err
	}
	if m.a != nil {
		m.a.Close()
	}
	m.tracker = track
	m.steering = ""
	m.awaitingFirst = false
	m.a = a
	m.events = ch
	m.initial = ""
	if o.ID != "" {
		m.initial = notice("resumed session", a.Info().ID) + "\n" + log.String()
	}
	m.request++
	m.pick = nil
	m.live.Reset()
	m.reasoning = nil
	m.last = ""
	m.flush()
	m.hasMessage = m.initial != ""
	return nil
}
func (m *ui) update(msg any) any {
	switch v := msg.(type) {
	case fileChoices:
		if v.token != m.request || m.pick == nil || m.pick.command != "@" {
			return nil
		}
		if v.err != nil {
			m.pick = nil
			return line(v.err.Error())
		}
		m.pick.all = v.choices
		m.pick.filter()
		return nil
	case modelList:
		if v.token != m.request {
			return nil
		}
		if v.err != nil {
			return line(v.err.Error())
		}
		var all []choice
		for _, id := range v.ids {
			all = append(all, choice{id, id})
		}
		return m.choose("models", "/model", all)
	case key:
		if v.Paste && m.pick == nil {
			m.input.InsertString(v.text)
			return nil
		}
		if m.pick != nil {
			return m.selection(v)
		}
		if m.complete(v) {
			return nil
		}
		switch v.name {
		case "@":
			if m.input.left == "" || strings.HasSuffix(m.input.left, " ") {
				return m.files()
			}
		case "ctrl+p", "up", "ctrl+n", "down":
			if v.name == "up" || v.name == "down" {
				delta := 1
				if v.name == "up" {
					delta = -1
				}
				if m.input.vertical(m.inputWidth(), delta) {
					return nil
				}
			}
			if len(m.history) > 0 {
				if m.cursor == len(m.history) {
					m.draft = m.input.Value()
				}
				if v.name == "up" || v.name == "ctrl+p" {
					m.cursor = max(0, m.cursor-1)
				} else {
					m.cursor = min(len(m.history), m.cursor+1)
				}
				text := m.draft
				if m.cursor < len(m.history) {
					text = m.history[m.cursor]
				}
				m.input.SetValue(text)
				return nil
			}
		case "ctrl+d":
			if m.input.Value() == "" {
				return quit{}
			}
		case "esc", "ctrl+c":
			if v.name == "ctrl+c" && m.input.Value() != "" {
				m.input.Reset()
				return nil
			}
			if m.busy {
				m.a.Stop()
			} else if v.name == "ctrl+c" {
				return quit{}
			}
			return nil
		case "shift+enter", "alt+enter":
			m.input.InsertString("\n")
			return nil
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			if text == "" {
				return nil
			}
			steer := m.busy && !strings.HasPrefix(text, "/")
			if steer && m.steering != "" {
				return nil
			}
			cmd, err := m.submit(text)
			if err != nil {
				return line("error: " + err.Error())
			}
			if !strings.HasPrefix(text, "/connect") {
				m.history = append(m.history, text)
			}
			m.cursor = len(m.history)
			m.draft = ""
			if steer {
				m.steering = text
			} else {
				m.input.Reset()
			}
			return cmd
		case "ctrl+v":
			s, err := clipboard.ReadAll()
			if err != nil {
				return line(err.Error())
			}
			m.input.InsertString(s)
			return nil
		}
		m.input.edit(v)
	}
	return nil
}
func (m *ui) submit(text string) (any, error) {
	ctx, home, i := m.ctx, m.home, m.a.Info()
	cmd, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)
	args := strings.Fields(arg)
	var choices []choice
	switch cmd {
	case "/q", "/quit", "/exit":
		return quit{}, nil
	case "/help":
		return line(help), nil
	case "/connect":
		if len(args) > 0 && args[0] == "add" {
			if len(args) < 4 || len(args) > 5 {
				return line(help), nil
			}
			p := g.Provider{Name: args[1], Protocol: args[2], URL: args[3]}
			if len(args) > 4 {
				p.Key = args[4]
			}
			if err := g.SaveProvider(ctx, home, p); err != nil {
				return nil, err
			}
			arg = p.Name
		}
		ps, err := g.ListProviders(ctx, home)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			if p.Name == arg {
				return m.change(g.Settings{Provider: p.Name}, "connected to", p.Name)
			}
			choices = append(choices, choice{p.Name + " · " + p.Protocol + " · " + p.URL, p.Name})
		}
		if arg != "" {
			return nil, errors.New("unknown provider")
		}
		if len(choices) == 0 {
			return line(help), nil
		}
		return m.choose("providers", "/connect", choices), nil
	case "/model":
		if arg != "" {
			return m.change(g.Settings{Model: arg}, "model changed to", arg)
		}
		ps, err := g.ListProviders(ctx, home)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			if p.Name == i.Provider {
				m.request++
				token := m.request
				return func() any {
					c, stop := context.WithTimeout(ctx, 20*time.Second)
					defer stop()
					ids, err := g.Models(c, p)
					return modelList{token, ids, err}
				}, nil
			}
		}
		return line("Choose a provider with /connect"), nil
	case "/effort":
		if arg == "" {
			for _, level := range strings.Fields("none minimal low medium high xhigh") {
				choices = append(choices, choice{level, level})
			}
			return m.choose("reasoning effort", "/effort", choices), nil
		}
		return m.change(g.Settings{Effort: arg}, "reasoning effort set to", arg)
	case "/rename":
		return m.change(g.Settings{Title: arg}, "session renamed to", arg)
	case "/resume", "/new":
		if cmd == "/resume" && arg == "" {
			sessions, err := g.ListSessions(ctx, home)
			if err != nil {
				return nil, err
			}
			for _, session := range sessions {
				choices = append(choices, choice{session.Title + " · " + session.ID, session.ID})
			}
			return m.choose("sessions", "/resume", choices), nil
		}
		o := g.Options{Home: home, Provider: i.Provider, Model: i.Model, Effort: i.Effort}
		if cmd == "/resume" {
			o.ID = arg
		}
		if err := m.start(o); err != nil {
			return nil, err
		}
		if cmd == "/new" {
			return notice("new session", m.a.Info().ID), nil
		}
		return m.initial, nil
	case "/plugins":
		names, err := g.ListPlugins(home)
		return line(strings.Join(names, "\n")), err
	case "/pick":
		return m.files(), nil
	case "/copy":
		if m.last == "" {
			return nil, errors.New("no answer to copy")
		}
		return line("Copied answer"), clipboard.WriteAll(m.last)
	default:
		if strings.HasPrefix(text, "/") {
			return line(help), nil
		}
		if err := m.a.Prompt(ctx, text); err != nil {
			return nil, err
		}
		if !m.busy {
			m.awaitingFirst = true
		}
		m.busy = true
		return nil, nil
	}

}
