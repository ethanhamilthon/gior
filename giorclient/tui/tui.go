package tui

import (
	"context"

	"errors"
	"fmt"
	"github.com/atotto/clipboard"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"slices"
	"strings"
	"sync/atomic"

	"time"
	"unicode"
)

type ui struct {
	saved                            atomic.Pointer[tokens]
	exclude                          []string
	noPlugins                        bool
	phase                            phase
	phaseStarted                     time.Time
	written                          int
	provisional                      strings.Builder
	streaming                        bool
	reportedError                    bool
	images                           imageStore
	tracker                          *tracker
	steering                         interface{ Cancel() bool }
	steerText                        string
	awaitingFirst                    bool
	repaintInput                     bool
	selected                         int
	ctx                              context.Context
	home                             string
	a                                *client.Client
	turn                             *g.Turn
	events                           <-chan g.Event
	input                            editor
	wrapped                          composerCache
	pin                              *panel
	initial, last, draft             string
	live                             strings.Builder
	markdown                         markdownBuffer
	hasMessage                       bool
	width, height, cursorRow, cursor int
	history                          []string
	pick                             *picker
	requests                         chan *interaction
	active                           *interaction
	waiting                          []*interaction
	answer                           editor
	running                          []*g.Execution
	loading                          bool
	options                          client.Options
	request                          uint64
	busy                             bool
	stepUsage                        *g.Usage

	started time.Time
}
type quit struct{}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
func (t tokens) notice(action, value string) string {
	return t.system(strings.TrimSpace(action + " " + flat(value)))
}
func (t tokens) system(s string) string {
	for strings.HasPrefix(s, "# ") {
		s = strings.TrimPrefix(s, "# ")
	}
	return t.muted + "-- " + s + reset
}
func (t tokens) line(s string) any { return t.system(flat(s)) }
func Run(ctx context.Context, o client.Options) error {
	ctx, cancel := context.WithCancel(ctx)
	m := newUI(ctx, o)
	defer func() {
		cancel()
		if m.a != nil {
			m.a.Close()
		}
	}()
	return m.run()
}

const welcome = "Welcome to Gior\nNo providers configured. The agent cannot run without a provider. Use /connect to add one."

func (m *ui) trustPicker() {
	if m.a.NeedsTrust {
		m.choose("Trust local plugins: "+strings.Join(m.a.Local, ", ")+"?", "trust", []choice{{"No", "no"}, {"Yes", "yes"}})
	}
}
func newUI(ctx context.Context, o client.Options) *ui {
	m := &ui{ctx: ctx, home: o.Home, width: 80, height: 24}
	m.size()
	o.Mode = "tui"
	m.tracker = new(tracker)
	o.Track = m.tracker.info
	var help strings.Builder
	for _, v := range commands {
		fmt.Fprintf(&help, "%s: %s\n", v.label, v.value)
	}
	o.NativeHelp = help.String()

	m.requests = make(chan *interaction)
	o.Module = m.module()
	m.options = o
	return m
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
				text := client.Visible(r.Text)
				if text != "" || (r.Text == "" && len(r.Images) == 0) {
					log.WriteString("\n" + m.userBlock(text))
				}
			case "assistant":
				if s := m.palette().renderMarkdown(r.Text, m.width); s != "" {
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
	m.steering, m.steerText = nil, ""
	m.awaitingFirst = false
	m.exclude, m.noPlugins = o.ExcludeBuiltins, o.NoPlugins

	m.initial = ""
	if o.ID != "" {
		m.initial = m.palette().notice("resumed session", m.a.Info().ID) + "\n" + log.String()
	}
	if m.a.Info().Provider == "" {
		m.initial += welcome + "\n"
	}
	m.request++
	m.pick = nil
	m.live.Reset()
	m.last = ""
	m.flush()
	m.hasMessage = m.initial != ""
	return nil
}
func (m *ui) cancelEditedSteering(before editor) {
	if m.input.raw() != before.raw() {
		m.steering.Cancel()
		m.steering, m.steerText = nil, ""
	}
}

func (m *ui) update(msg any) any {
	switch v := msg.(type) {
	case mentionChoices:
		if v.token != m.request || m.pick == nil || m.pick.command != "@" {
			return nil
		}
		if v.err != nil {
			m.pick = nil
			return m.palette().line(v.err.Error())
		}
		m.pick.dirs = v.dirs

		m.pick.all = v.choices
		m.pick.filter()
		return nil
	case dropped:
		if v.err != nil {
			return m.palette().line(v.err.Error())
		}
		return m.palette().line(fmt.Sprintf("Dropped %d outputs, %d images", v.change.Outputs, v.change.Images))
	case loaded:
		m.loading = false
		if v.err != nil {
			return m.palette().line(v.err.Error())
		}
		m.trustPicker()
		return m.palette().line("Packages reloaded")
	case finished:
		m.running = slices.DeleteFunc(m.running, func(e *g.Execution) bool { return e == v.exec })
		m.a.Refresh(m.ctx)
		if v.err != nil && !errors.Is(v.err, context.Canceled) {
			return m.palette().line(v.err.Error())
		}
		return nil
	case key:
		if m.steering != nil {
			defer m.cancelEditedSteering(m.input)
		}
		if v.name == "ctrl+c" && len(m.running) > 0 {
			m.running[0].Stop()
			return nil
		}
		if m.active != nil {
			return m.respond(v)
		}
		if m.loading || m.a == nil {
			return nil
		}

		if v.Paste && m.pick == nil {
			m.input.InsertString(v.text)
			return nil
		}
		if m.pick != nil {
			return m.selection(v)
		}
		completion, handled := m.complete(v)
		if handled {
			return nil
		}
		if m.pin != nil {
			if v.name == "esc" {
				m.pin = nil
				return nil
			}
			if m.pin.scroll(v.name) {
				return nil
			}
		}
		if v.name == "esc" && m.busy {
			m.stop()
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
				return m.palette().line(g.ErrBusy.Error())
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
			if completion != "" {
				text = completion
			}
			if text == "" {
				return nil
			}
			command := m.isCommand(text)
			if !command && strings.HasPrefix(raw, "/") {
				text = raw
			}
			history := text

			steer := m.busy && !command
			if steer && m.steering != nil {
				return nil
			}
			cmd, err := m.submit(text)
			if err != nil {
				return m.palette().line("error: " + err.Error())
			}
			if name, _, _ := strings.Cut(text, " "); name != "/connect" {
				m.history = append(m.history, history)
			}
			m.cursor = len(m.history)
			m.draft = ""
			if completion != "" {
				m.input.left = strings.TrimSuffix(m.input.left, m.input.slashToken())
			} else if !steer {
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
	if m.a != nil {
		m.a.Stop()
	}
}

func (m *ui) submit(text string) (any, error) {
	ctx, home, i := m.ctx, m.home, m.a.Info()
	cmd, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)

	var choices []choice
	if m.busy {
		switch cmd {
		case "/resume", "/new", "/quit", "/drop":
			return nil, g.ErrBusy
		}
	}
	switch cmd {
	case "/stop":
		m.stop()
		return nil, nil
	case "/reload":
		return m.reload(nil), nil
	case "/drop":
		return m.drop(arg)
	case "/quit":
		return quit{}, nil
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
		m.pin = nil
		if cmd == "/new" {
			return m.palette().notice("new session", m.a.Info().ID), nil
		}
		return m.initial, nil
	default:
		for _, c := range m.a.Commands() {
			if cmd == commandLabel(c) {
				exec := c.Run(i.ID)
				m.running = append(m.running, exec)
				return func() any { return finished{exec, exec.Wait()} }, nil
			}
		}
		in := g.Input{Text: text}
		if m.busy {
			s, err := m.a.Selected().Steer(in)
			if err != nil {
				return nil, err
			}
			m.steering, m.steerText = s, text
		} else {
			m.tracker.info(ctx, []any{"reset"})
			t, e := m.a.Prompt(ctx, in)
			if e != nil {
				return nil, e
			}
			m.turn, m.events = t, t.Event()
		}
		if !m.busy {
			m.awaitingFirst = true
		}
		m.busy = true
		return nil, nil
	}

}
