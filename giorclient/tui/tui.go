package tui

import (
	"context"
	"errors"
	"fmt"
	"github.com/atotto/clipboard"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
	"sync"
	"time"
	"unicode"
)

type ui struct {
	exclude                          []string
	noPlugins                        bool
	streamingLua                     bool
	provisional                      strings.Builder
	streaming                        bool
	reportedError                    bool
	images                           imageStore
	reasoning                        []rune
	writingAfter                     int // Last helper operation seen when assistant text arrived.
	tracker                          *tracker
	steering                         string
	awaitingFirst                    bool
	repaintInput                     bool
	selected                         int
	ctx                              context.Context
	home                             string
	a                                *client.Client
	events                           <-chan g.Event
	input                            editor
	wrapped                          composerCache
	initial, last, draft             string
	live                             strings.Builder
	markdown                         markdownBuffer
	hasMessage                       bool
	width, height, cursorRow, cursor int
	history                          []string
	pick                             *picker
	form                             *providerForm
	request                          uint64
	busy                             bool
	stepUsage                        *g.Usage
	pending                          g.Settings
	started                          time.Time
}
type quit struct{}
type modelList struct {
	token     uint64
	ids       []string
	providers []string
	err       error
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
func (m *ui) nextProvider() string {
	if m.pending.Provider != "" {
		return m.pending.Provider
	}
	return m.a.Info().Provider
}

// keepEffort carries the current effort over a provider switch, which would otherwise reset it.
func (m *ui) keepEffort(settings g.Settings, current string) g.Settings {
	if settings.Provider != "" && settings.Effort == "" {
		settings.Effort = m.pending.Effort
		if settings.Effort == "" {
			settings.Effort = current
		}
	}
	return settings
}
func (m *ui) change(settings g.Settings, action, value string) (any, error) {
	settings = m.keepEffort(settings, m.a.Info().Effort)
	if m.busy {
		if settings.Provider != "" && settings.Provider != m.nextProvider() {
			m.pending = g.Settings{Provider: settings.Provider}
		}
		if settings.Model != "" {
			m.pending.Model = settings.Model
		}
		if settings.Effort != "" {
			m.pending.Effort = settings.Effort
		}
		return notice("next request: "+action, value), nil
	}
	if err := m.a.Change(m.ctx, settings); err != nil {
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
	return muted + "-- " + s + reset
}
func line(s string) any { return system(flat(s)) }
func Run(ctx context.Context, o client.Options) error {
	m, e := newUI(ctx, o)
	if e != nil {
		return e
	}
	defer m.a.Close()
	return m.run()
}

const welcome = "Welcome to Gior\nNo providers configured. The agent cannot run without a provider. Use /connect to add one."

func (m *ui) trustPicker() {
	if m.a.NeedsTrust {
		m.choose("Trust local plugins: "+strings.Join(m.a.Local, ", ")+"?", "trust", []choice{{"No", "no"}, {"Yes", "yes"}})
	}
}
func newUI(ctx context.Context, o client.Options) (*ui, error) {
	m := &ui{ctx: ctx, home: o.Home, width: 80, height: 24}
	m.size()
	o.Mode = "tui"
	m.tracker = new(tracker)
	o.Track = m.tracker.info
	var help strings.Builder
	for _, v := range commands {
		fmt.Fprintf(&help, "%s: %s\n", v.label, v.value)
	}
	o.Source += "\n" + fmt.Sprintf("require('gior').skill({name='commands',desc='Interactive commands',body=%q})", help.String())
	a, e := client.Open(ctx, o)
	if e != nil {
		return nil, e
	}
	m.a = a
	if e = m.start(o); e != nil {
		a.Close()
		return nil, e
	}
	m.trustPicker()
	return m, nil
}
func (m *ui) start(o client.Options) error {
	if m.busy {
		return g.ErrBusy
	}
	var log strings.Builder
	if o.ID != "" {
		s, err := m.a.Get(m.ctx, o.ID)
		if err != nil {
			return err
		}
		for _, r := range s.Records {
			switch r.Role {
			case "user":
				if r.Text != "" || len(r.Images) == 0 {
					log.WriteString("\n" + m.userBlock(r.Text))
				}
			case "assistant":
				if s := renderMarkdown(r.Text, m.width); s != "" {
					fmt.Fprintf(&log, "\n%s\n", s)
				}
			}
		}
	}
	if err := m.a.Select(m.ctx, o); err != nil {
		return err
	}
	m.events = nil
	m.images = imageStore{}
	m.steering = ""
	m.awaitingFirst = false
	m.exclude, m.noPlugins = o.ExcludeBuiltins, o.NoPlugins

	m.initial = ""
	if o.ID != "" {
		m.initial = notice("resumed session", m.a.Info().ID) + "\n" + log.String()
	}
	if ps, e := m.a.Providers(m.ctx); e == nil && len(ps) == 0 {
		m.initial += welcome + "\n"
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
	case mentionChoices:
		if v.token != m.request || m.pick == nil || m.pick.command != "@" {
			return nil
		}
		if v.err != nil {
			m.pick = nil
			return line(v.err.Error())
		}
		m.pick.dirs = v.dirs
		m.pick.pluginNames = v.pluginNames
		m.pick.all = v.choices
		m.pick.filter()
		return nil
	case modelList:
		if v.token != m.request {
			return nil
		}
		var all []choice
		providers := map[choice]string{}
		for i, id := range v.ids {
			item := choice{id, id}
			if i < len(v.providers) {
				name := v.providers[i]
				item.label = name + " · " + id
				providers[item] = name
			}
			all = append(all, item)
		}
		msg := m.choose("models", "/model", all)
		if len(all) > 0 {
			m.pick.modelProviders = providers
		}
		if v.err != nil {
			return line(v.err.Error())
		}
		return msg
	case key:
		if v.name == "esc" && m.busy {
			m.stop()
			return nil
		}
		if m.form != nil {
			return m.providerKey(v)
		}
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
			if m.input.left == "" || strings.HasSuffix(m.input.left, " ") || strings.HasSuffix(m.input.left, "\n") {
				return m.mentions()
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
					m.draft = m.input.raw()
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
				m.input = editor{left: text}
				return nil
			}
		case "ctrl+d":
			if m.busy {
				return line(g.ErrBusy.Error())
			}
			if m.input.raw() == "" {
				return quit{}
			}
		case "esc":
			return nil
		case "ctrl+c":
			if m.input.raw() != "" {
				m.input.Reset()
				return nil
			}
			if m.busy {
				m.stop()
			} else {
				return quit{}
			}
			return nil
		case "shift+enter", "alt+enter":
			m.input.InsertString("\n")
			return nil
		case "enter":
			raw := m.input.raw()
			text := strings.TrimSpace(raw)
			if text == "" {
				return nil
			}
			command := isCommand(text)
			if !command && strings.HasPrefix(raw, "/") {
				text = raw
			}
			history := text
			text = expandFrames(text, 0)
			steer := m.busy && !command
			if steer && m.steering != "" {
				return nil
			}
			cmd, err := m.submit(text)
			if err != nil {
				return line("error: " + err.Error())
			}
			if name, _, _ := strings.Cut(text, " "); name != "/connect" {
				m.history = append(m.history, history)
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
			return m.paste(clipboardPNG, clipboard.ReadAll)
		}
		m.input.edit(v)
	}
	return nil
}

func (m *ui) stop() {
	if m.busy {
		m.a.Stop()
	}
}

func (m *ui) submit(text string) (any, error) {
	ctx, home, i := m.ctx, m.home, m.a.Info()
	cmd, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)
	args := strings.Fields(arg)
	var choices []choice
	if m.busy {
		switch cmd {
		case "/resume", "/new", "/quit":
			return nil, g.ErrBusy
		}
	}
	switch cmd {
	case "/stop":
		m.stop()
		return nil, nil
	case "/reload":
		if err := m.a.Reload(ctx); err != nil {
			return nil, err
		}
		m.trustPicker()
		return line("Packages reloaded"), nil
	case "/quit":
		return quit{}, nil
	case "/connect":
		if len(args) > 0 && args[0] == "add" {
			if len(args) < 4 || len(args) > 5 {
				return line("Expected /connect add NAME PROTOCOL BASE_URL [KEY]"), nil
			}
			p := g.Provider{Name: args[1], Protocol: args[2], URL: args[3]}
			if len(args) > 4 {
				p.Key = args[4]
			}
			if err := m.a.SaveProvider(ctx, p); err != nil {
				return nil, err
			}
			arg = p.Name
		}
		ps, err := m.a.Providers(ctx)
		if err != nil {
			return nil, err
		}
		if arg == "" {
			return m.providers(ps), nil
		}
		for _, p := range ps {
			if p.Name == arg {
				return m.change(g.Settings{Provider: p.Name}, "connected to", p.Name)
			}
		}
		return nil, errors.New("unknown provider")
	case "/model":
		if arg != "" {
			return m.change(g.Settings{Model: arg}, "model changed to", arg)
		}
		ps, err := m.a.Providers(ctx)
		if err != nil {
			return nil, err
		}
		if len(ps) == 0 {
			return line("Choose a provider with /connect"), nil
		}
		m.request++
		token := m.request
		return func() any { return listModels(ctx, ps, token) }, nil
	case "/effort":
		if arg == "" {
			for _, level := range strings.Fields("none low medium high xhigh max") {
				choices = append(choices, choice{level, level})
			}
			return m.choose("reasoning effort", "/effort", choices), nil
		}
		return m.change(g.Settings{Effort: arg}, "reasoning effort set to", arg)
	case "/resume", "/new":
		if cmd == "/resume" && arg == "" {
			sessions, err := m.a.LocalSessions(ctx)
			if err != nil {
				return nil, err
			}
			for _, session := range sessions {
				choices = append(choices, choice{session.Title + " · " + session.ID, session.ID})
			}
			return m.choose("sessions", "/resume", choices), nil
		}
		o := client.Options{NoPlugins: m.noPlugins, ExcludeBuiltins: m.exclude, Home: home, Provider: i.Provider, Model: i.Model, Effort: i.Effort}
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
	default:
		// Pasted images stay on disk as @path mentions; the model opens them with view.
		in := g.Input{Text: text}
		if m.busy {
			if e := m.a.Current().Steer(in); e != nil {
				return nil, e
			}
		} else {
			m.tracker.info(ctx, []any{"reset"})
			t, e := m.a.Prompt(ctx, in)
			if e != nil {
				return nil, e
			}
			m.events = t.Event()
		}
		if !m.busy {
			m.awaitingFirst = true
		}
		m.busy = true
		return nil, nil
	}

}
func listModels(ctx context.Context, ps []g.Provider, token uint64) modelList {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	type result struct {
		ids []string
		err error
	}
	results := make([]result, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() { defer wg.Done(); results[i].ids, results[i].err = g.Models(ctx, p) }()
	}
	wg.Wait()
	list := modelList{token: token}
	for i, res := range results {
		name := ps[i].Name
		if res.err != nil {
			list.err = errors.Join(list.err, fmt.Errorf("%s: %w", name, res.err))
			continue
		}
		for _, id := range res.ids {
			list.ids = append(list.ids, id)
			list.providers = append(list.providers, name)
		}
	}
	return list
}
