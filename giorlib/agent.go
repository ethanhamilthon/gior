// Package giorlib runs one agent per Start. Clients must drain events until Close.
package giorlib

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LuaFunction runs synchronously in the plugin VM. An error raises a Lua error.
type LuaFunction func(context.Context, []any) (any, error)

// LuaPackage maps Lua function names to client callbacks.
type LuaPackage map[string]LuaFunction

type Options struct {
	ExcludeBuiltins                        []string
	NoPlugins                              bool
	Home, ID, CWD, Provider, Model, Effort string
	Lua                                    string     `json:"-"` // Optional Lua source run before user plugins on every Start.
	Package                                LuaPackage `json:"-"` // Functions for require("client"); nil means an empty module.
}
type Settings struct{ Provider, Model, Effort, Title string }
type Event struct {
	Old, New  string `json:",omitempty"`
	Automatic bool   `json:",omitempty"`
	Kind      string
	SessionID string
	TurnID    string `json:",omitempty"`
	Text      string `json:",omitempty"`
	Usage     *Usage `json:",omitempty"`
}

var ErrClosed = errors.New("agent closed")
var ErrBusy = errors.New("agent busy")

func newID() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

// The worker exclusively owns history and the provider stream. The mutex
// protects the inbox and the transition between steering and starting a new turn.
type Agent struct {
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	events         chan Event
	wake           chan struct{}
	db             *sql.DB
	tools          tools
	history        []Record
	mu             sync.Mutex
	info           Info
	pending        []string
	busy, stopping bool
	turn           string
	stop           context.CancelFunc
	turnCtx        context.Context
	commands       chan command
	writes         chan command
	closed         bool
}
type command struct {
	fn   func() error
	done chan error
}

// Start creates a new session or resumes Options.ID. Cancel ctx or call Close to release it.
func Start(ctx context.Context, o Options) (*Agent, <-chan Event, error) {
	if o.Home == "" {
		return nil, nil, errors.New("home required")
	}
	home, err := filepath.Abs(o.Home)
	if err != nil {
		return nil, nil, err
	}
	db, err := open(home)
	if err != nil {
		return nil, nil, err
	}
	a := &Agent{db: db, events: make(chan Event, 128), done: make(chan struct{}), wake: make(chan struct{}, 1), commands: make(chan command)}
	a.ctx, a.cancel = context.WithCancel(ctx)
	fail := func(err error) (*Agent, <-chan Event, error) {
		a.cancel()
		if a.tools.plugins != nil {
			a.tools.close()
		}
		db.Close()
		return nil, nil, err
	}
	if o.ID != "" {
		s, err := load(ctx, db, o.ID)
		if err != nil {
			return fail(err)
		}
		a.info = s.Info
		a.history = s.Records
	} else {
		cwd, err := filepath.Abs(o.CWD)
		if err != nil {
			return fail(err)
		}
		a.info = Info{ID: newID(), CWD: cwd, Title: "New session", Provider: o.Provider, Model: o.Model, Effort: o.Effort}
	}
	a.tools.exclude = o.ExcludeBuiltins
	a.tools.noPlugins = o.NoPlugins
	if err = a.tools.init(ctx, home, a.info, o.Lua, o.Package); err != nil {
		return fail(err)
	}
	if o.ID == "" {
		if err = a.commit(a.info); err != nil {
			return fail(err)
		}
	}
	a.tools.resumed = o.ID != ""
	a.writes = make(chan command)
	a.tools.update = a.pluginUpdate
	a.tools.session = a.session
	a.tools.start(a.info)
	go a.run()
	return a, a.events, nil
}
func (a *Agent) Info() Info { a.mu.Lock(); defer a.mu.Unlock(); return a.info }
func (a *Agent) commit(i Info, records ...Record) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, err := json.Marshal(i)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO sessions VALUES(?,?,?)", i.ID, time.Now().UnixNano(), string(raw)); err != nil {
		return err
	}
	for _, r := range records {
		raw, err = json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO history(session,data) VALUES(?,?)", i.ID, string(raw)); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.mu.Lock()
	a.info = i
	a.mu.Unlock()
	a.history = append(a.history, records...)
	return nil
}

// Prompt queues text. input.accepted signals persistence; input.rejected signals a discarded steer.
func (a *Agent) Prompt(ctx context.Context, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("empty prompt")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.ctx.Err() != nil {
		return ErrClosed
	}
	if a.stopping {
		return ErrBusy
	}
	if a.info.Provider == "" || a.info.Model == "" {
		return errors.New("select provider and model first")
	}
	a.pending = append(a.pending, text)
	if !a.busy {
		a.busy = true
		a.turnCtx, a.stop = context.WithCancel(a.ctx)
		a.wake <- struct{}{}
	}
	return nil
}

// Stop requests cancellation of this turn without closing the session.
func (a *Agent) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy {
		a.stopping = true
		a.stop()
	}
}
func (a *Agent) Close() { a.cancel(); <-a.done }
func (a *Agent) idle(ctx context.Context, fn func() error) error {
	a.mu.Lock()
	busy := a.busy
	a.mu.Unlock()
	if busy {
		return ErrBusy
	}
	return a.command(ctx, fn)
}
func (a *Agent) command(ctx context.Context, fn func() error) error {
	return a.submit(ctx, a.commands, command{fn, make(chan error, 1)})
}
func (a *Agent) submit(ctx context.Context, queue chan command, cmd command) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.ctx.Done():
		return ErrClosed
	case queue <- cmd:
	}
	return <-cmd.done
}
func (a *Agent) Mentions(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := a.idle(ctx, func() error {
		// A mention source can block on a direct provider request. Honor both
		// the caller's cancellation and shutdown of the plugin host.
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(a.ctx, cancel)
		defer stop()
		v, err := awaitLua(a, func() (any, error) { return a.tools.call(callCtx, "return collect_mentions()") })
		if callCtx.Err() != nil {
			return callCtx.Err()
		}
		if err != nil {
			return err
		}
		m, _ := v.(map[string]any)
		for k, x := range m {
			if s, ok := x.(string); ok {
				out[k] = s
			}
		}
		return nil
	})
	return out, err
}
func (a *Agent) emit(kind, text string) {
	i := a.Info()
	evt := Event{Kind: kind, SessionID: i.ID, TurnID: a.turn, Text: text}
	if kind == "turn.finished" {
		evt.Usage = &i.Usage
	}
	a.deliver(evt)
}
func (a *Agent) deliver(evt Event) {
	i := a.Info()
	kind := evt.Kind
	if kind != "text.delta" && kind != "reasoning.delta" && kind != "input.rejected" {
		hook := evt
		if kind == "input.accepted" {
			hook.Kind = "prompt"
		}
		a.mu.Lock()
		running := a.busy && !a.stopping
		a.mu.Unlock()
		a.tools.enqueue(i, running, hook)
	}
	// Prefer delivery even if shutdown races with a queued event.
	select {
	case a.events <- evt:
		return
	default:
	}
	if kind == "text.delta" || kind == "reasoning.delta" {
		select {
		case a.events <- evt:
		case <-a.turnCtx.Done():
		}
		return
	}
	select {
	case a.events <- evt:
	case <-a.ctx.Done():
	}
}
func (a *Agent) run() {
	defer close(a.done)
	defer close(a.events)
	defer a.db.Close()
	defer a.tools.shutdown()
	a.emit("app.started", "")
	a.emit("session.started", "")
	for {
		select {
		case <-a.ctx.Done():
			a.mu.Lock()
			a.closed = true
			a.mu.Unlock()
			for _, k := range []string{"session.closed", "app.quit"} {
				ev := Event{Kind: k, SessionID: a.info.ID}
				a.tools.enqueue(a.info, false, ev)
				select {
				case a.events <- ev:
				default:
				}
			}
			return
		case cmd := <-a.commands:
			a.handle(cmd)
		case cmd := <-a.writes:
			a.handle(cmd)
		case <-a.wake:
			a.runTurn()
		}
	}
}
func (a *Agent) runTurn() {
	a.turn = newID()
	ctx := a.turnCtx
	a.emit("turn.started", "")
	var err error
	for {
		a.mu.Lock()
		pending := a.pending
		a.pending = nil
		a.mu.Unlock()
		var unaccepted []string
		for index, text := range pending {
			if ctx.Err() != nil {
				err = ctx.Err()
				unaccepted = pending[index:]
				break
			}
			i := a.Info()
			before := i
			if len(a.history) == 0 && i.Title == "New session" {
				r := []rune(strings.TrimSpace(text))
				i.Title = string(r[:min(len(r), 72)])
			}
			err = a.commit(i, Record{Role: "user", Text: text})
			if err != nil {
				unaccepted = pending[index:]
				break
			}
			a.changes(before, i, true)
			a.emit("input.accepted", text)
		}
		var more bool
		if err == nil {
			more, err = a.step(ctx)
		}
		a.mu.Lock()
		if err == nil && !a.stopping && (more || len(a.pending) > 0) {
			a.mu.Unlock()
			continue
		}
		if a.stopping || ctx.Err() != nil {
			err = context.Canceled
		}
		rejected := append(unaccepted, a.pending...)
		a.pending = nil
		a.stop()
		a.busy = false
		a.stopping = false
		a.mu.Unlock()
		for _, text := range rejected {
			a.emit("input.rejected", text)
		}
		status := "completed"
		if errors.Is(err, context.Canceled) {
			status = "stopped"
		} else if err != nil {
			status = "failed"
			a.emit("error", err.Error())
		}
		a.emit("turn.finished", status)
		a.turn = ""
		return
	}
}
func (a *Agent) step(ctx context.Context) (bool, error) {
	i := a.Info()
	p, err := lookupProvider(ctx, a.db, i.Provider)
	if err != nil {
		return false, err
	}

	a.emit("step.started", "")
	r, u, err := a.stream(ctx, p, i)
	if err != nil {
		return false, err
	}
	i = a.Info()
	i.Usage.Input += u.Input
	i.Usage.Output += u.Output
	i.Usage.Cached += u.Cached
	i.Usage.CacheBase += u.CacheBase
	i.Usage.LastCached, i.Usage.LastCacheBase = u.Cached, u.CacheBase
	i.Usage.Context = u.Input + u.Output
	batch := []Record{r}
	for _, c := range r.Calls {
		a.emit("tool.started", c.Arguments)
		result, problem := awaitLua(a, func() (Record, error) { return a.tools.execute(ctx, c), nil })
		if problem != nil {
			return false, ctx.Err()
		}
		batch = append(batch, result)
		a.emit("tool.finished", result.Text)
	}
	// A tool call and all its results must survive a crash together.
	i.Title = a.Info().Title
	if err = a.commit(i, batch...); err != nil {
		return false, err
	}
	a.emit("step.finished", "")
	return len(r.Calls) > 0, ctx.Err()
}
