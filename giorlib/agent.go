// Package giorlib runs concurrent session turns on a shared runtime.
package giorlib

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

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

type Options struct {
	Database   string
	Modules    map[string]Module
	Packages   []Package
	Diagnostic func(error)
}
type ReloadOptions struct {
	Modules  map[string]Module
	Packages []Package
}
type TurnOptions struct {
	SessionID, CWD, Provider, Model, Effort string
	DraftID                                 string // Optional previously reserved session ID.
	Input                                   Input
}
type Runtime struct {
	shutdown        chan struct{}
	db              *sql.DB
	mu              sync.Mutex
	closed, loading bool
	active          map[string]*Turn
	states          map[string]*repl
	drafts          map[string]bool
	registry        *registry
	diagnostic      func(error)
}
type Turn struct {
	rt       *Runtime
	ctx      context.Context
	stop     context.CancelFunc
	events   chan Event
	id, turn string
	info     Info
	history  []Record
	state    *repl
	mu       sync.Mutex
	pending  []Record
	finished bool
}

func Open(o Options) (*Runtime, error) {
	db, e := open(o.Database)
	if e != nil {
		return nil, e
	}
	r := &Runtime{shutdown: make(chan struct{}), db: db, active: map[string]*Turn{}, states: map[string]*repl{}, diagnostic: o.Diagnostic}
	r.registry, e = r.build(context.Background(), ReloadOptions{o.Modules, o.Packages}, false)
	if e != nil {
		db.Close()
		return nil, e
	}
	return r, nil
}
func (r *Runtime) Initialize(ctx context.Context, o ReloadOptions) error {
	return r.reload(ctx, o, false)
}
func (r *Runtime) Reload(ctx context.Context, o ReloadOptions) error { return r.reload(ctx, o, true) }
func (r *Runtime) reload(ctx context.Context, o ReloadOptions, strict bool) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrClosed
	}
	if len(r.active) > 0 || r.loading {
		r.mu.Unlock()
		return ErrBusy
	}
	r.loading = true
	r.mu.Unlock()
	next, e := r.build(ctx, o, strict)
	r.mu.Lock()
	old := r.registry
	if e == nil {
		r.registry = next
	}
	r.loading = false
	r.mu.Unlock()
	if e == nil {
		old.close()
	}
	return e
}
func (r *Runtime) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	if r.loading {
		r.mu.Unlock()
		return ErrBusy
	}
	r.closed = true
	close(r.shutdown)
	var turns []*Turn
	for _, t := range r.active {
		turns = append(turns, t)
		t.Stop()
	}
	r.mu.Unlock()
	for _, t := range turns {
		for range t.events {
		}
	}
	r.registry.close()
	for _, s := range r.states {
		s.vm.Close()
	}
	return r.db.Close()
}
func (t *Turn) Event() <-chan Event { return t.events }
func (t *Turn) SessionID() string   { return t.id }
func (t *Turn) Stop()               { t.stop() }
func (t *Turn) Steer(in Input) error {
	rec, e := in.record()
	if e != nil {
		return e
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished || t.ctx.Err() != nil {
		return ErrClosed
	}
	t.pending = append(t.pending, rec)
	return nil
}
func validEffort(e string) bool {
	switch e {
	case "", "none", "low", "medium", "high", "xhigh", "max":
		return true
	}
	return false
}
func apply(i *Info, s Settings) {
	if s.Title != "" {
		i.Title = s.Title
	}
	if s.Provider != "" && s.Provider != i.Provider {
		i.Provider = s.Provider
		i.Model = ""
		i.Effort = ""
	}
	if s.Model != "" {
		i.Model = s.Model
	}
	if s.Effort != "" {
		i.Effort = s.Effort
	}
}
func (r *Runtime) Update(ctx context.Context, id string, s Settings) error {
	return r.update(ctx, id, s, "")
}
func (r *Runtime) update(ctx context.Context, id string, s Settings, expected string) error {
	if !validEffort(s.Effort) {
		return errors.New("invalid effort")
	}
	tx, e := r.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	i, e := lookup(tx, id)
	if e != nil {
		return e
	}
	if expected != "" && expected != i.Title {
		return nil
	}
	before := i
	apply(&i, s)
	if before == i {
		return nil
	}
	if e = save(tx, i); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	r.mu.Lock()
	reg := r.registry
	r.mu.Unlock()
	if reg != nil {
		reg.notify(nil, i, Event{Kind: "session.updated", SessionID: id})
	}
	return nil
}
func lookup(tx *sql.Tx, id string) (i Info, e error) {
	var raw []byte
	e = tx.QueryRow("SELECT data FROM sessions WHERE id=?", id).Scan(&raw)
	if e == nil {
		e = json.Unmarshal(raw, &i)
	}
	return
}
func save(tx *sql.Tx, i Info) error {
	i.UpdatedAt = time.Now().UnixNano()
	i.Active = false
	_, e := tx.Exec("INSERT OR REPLACE INTO sessions VALUES(?,?,?)", i.ID, i.UpdatedAt, encoded(i))
	return e
}

// Draft reserves a session ID for clients that must expose it before the first prompt.
func (r *Runtime) Draft() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.drafts == nil {
		r.drafts = map[string]bool{}
	}
	id := newID()
	r.drafts[id] = true
	return id
}
func (r *Runtime) Turn(ctx context.Context, o TurnOptions) (*Turn, error) {
	rec, e := o.Input.record()
	if e != nil {
		return nil, e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, ErrClosed
	}
	if r.loading {
		return nil, ErrBusy
	}
	id := o.SessionID
	fresh := id == ""
	if o.DraftID != "" {
		if !fresh || !r.drafts[o.DraftID] {
			return nil, errors.New("invalid draft ID")
		}
		id = o.DraftID
	} else if fresh {
		id = newID()
	}
	if r.active[id] != nil {
		return nil, ErrBusy
	}
	tx, e := r.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var pid int
	e = tx.QueryRow("SELECT pid FROM locks WHERE session=?", id).Scan(&pid)
	if e == nil {
		if syscall.Kill(pid, 0) != syscall.ESRCH {
			return nil, ErrBusy
		}
	} else if e != sql.ErrNoRows {
		return nil, e
	}
	i := Info{ID: id, CWD: o.CWD, Title: "New session", CreatedAt: time.Now().UnixNano()}
	if !fresh {
		i, e = lookup(tx, id)
		if e != nil {
			return nil, e
		}
		if o.CWD != "" && o.CWD != i.CWD {
			return nil, errors.New("different session cwd")
		}
	}
	apply(&i, Settings{Provider: o.Provider, Model: o.Model, Effort: o.Effort})
	if i.Provider == "" || i.Model == "" {
		return nil, errors.New("select provider and model first")
	}
	if !validEffort(i.Effort) {
		return nil, errors.New("unsupported effort")
	}
	hist, e := query[Record](ctx, tx, "SELECT data FROM history WHERE session=? ORDER BY seq", id)
	if e != nil {
		return nil, e
	}
	t := &Turn{rt: r, events: make(chan Event, 128), turn: newID(), id: id, info: i, history: hist}
	if _, e = tx.Exec("INSERT OR REPLACE INTO locks VALUES(?,?,?)", id, os.Getpid(), t.turn); e != nil {
		return nil, e
	}
	if e = save(tx, i); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	delete(r.drafts, id)
	state := r.states[id]
	if state == nil || state.count != len(hist) {
		if state != nil {
			state.vm.Close()
		}
		state = newRepl()
		r.states[id] = state
		if len(hist) > 0 {
			t.pending = append(t.pending, Record{Role: "user", Text: "[REPL state has been reset. Previous variables and functions are unavailable. Conversation history is preserved.]"})
		}
	}
	t.state = state
	t.pending = append(t.pending, rec)
	t.ctx, t.stop = context.WithCancel(ctx)
	r.active[id] = t
	if fresh {
		r.registry.notify(t, i, Event{Kind: "session.created", SessionID: id, TurnID: t.turn})
	}
	go t.run()
	return t, nil
}
func (t *Turn) commit(i Info, records ...Record) error {
	tx, e := t.rt.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	current, e := lookup(tx, t.id)
	if e != nil {
		return e
	}
	current.Usage = i.Usage
	if current.Title == "New session" {
		current.Title = i.Title
	}
	if e = save(tx, current); e != nil {
		return e
	}
	for _, rec := range records {
		if _, e = tx.Exec("INSERT INTO history(session,data) VALUES(?,?)", t.id, encoded(rec)); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	i.Title = current.Title
	t.info = i
	t.history = append(t.history, records...)
	return nil
}
func (t *Turn) emit(kind, text string) {
	ev := Event{Kind: kind, Text: text, SessionID: t.id, TurnID: t.turn}
	if kind == "step.finished" {
		usage := t.info.Usage
		ev.Usage = &usage
	}
	select {
	case t.events <- ev:
	default:
		select {
		case t.events <- ev:
		case <-t.ctx.Done():
		}
	}
	switch kind {
	case "input.accepted":
		ev.Kind = "prompt"
	case "turn.started", "error", "step.started", "step.finished", "tool.started", "tool.finished", "skill.read":
	default:
		return
	}
	t.rt.registry.notify(t, t.info, ev)
}
func (t *Turn) run() {
	defer close(t.events)
	defer t.stop()
	t.emit("turn.started", "")
	err := t.state.prepare(t)
	for err == nil {
		t.mu.Lock()
		batch := t.pending
		t.pending = nil
		t.mu.Unlock()
		for idx, rec := range batch {
			i := t.info
			if len(t.history) == 0 && i.Title == "New session" {
				s := []rune(strings.TrimSpace(rec.Text))
				i.Title = string(s[:min(len(s), 72)])
			}
			if err = t.commit(i, rec); err != nil {
				for _, x := range batch[idx:] {
					t.emit("input.rejected", x.Text)
				}
				break
			}
			t.emit("input.accepted", rec.Text)
		}
		if err != nil {
			break
		}
		var more bool
		more, err = t.step(t.ctx)
		t.mu.Lock()
		done := !more && len(t.pending) == 0 || err != nil
		t.finished = done
		t.mu.Unlock()
		if done {
			break
		}
	}
	t.mu.Lock()
	t.finished = true
	rest := t.pending
	t.mu.Unlock()
	for _, rec := range rest {
		t.emit("input.rejected", rec.Text)
	}
	t.state.count = len(t.history)
	t.state.call = CallContext{}
	t.state.reg = nil
	t.state.out.Reset()
	if _, e := t.rt.db.Exec("DELETE FROM locks WHERE session=? AND owner=?", t.id, t.turn); e != nil {
		err = fmt.Errorf("unlock: %w", e)
	}
	status := "completed"
	if t.ctx.Err() != nil {
		status = "stopped"
	} else if err != nil {
		status = "failed"
		t.emit("error", err.Error())
	}
	u := t.info.Usage
	ev := Event{Kind: "turn.finished", SessionID: t.id, TurnID: t.turn, Text: status, Usage: &u}
	if status != "completed" {
		other := ev
		other.Kind = "turn." + map[string]string{"stopped": "cancelled", "failed": "error"}[status]
		t.rt.registry.notify(t, t.info, other)
	}
	t.rt.registry.notify(t, t.info, ev)
	t.rt.mu.Lock()
	delete(t.rt.active, t.id)
	t.rt.mu.Unlock()
	// A reader may start the next turn immediately after receiving this event.
	select {
	case t.events <- ev:
	default:
		select {
		case t.events <- ev:
		case <-t.rt.shutdown:
		}
	}
}
func (a *Turn) step(ctx context.Context) (bool, error) {
	i := a.info
	p, err := lookupProvider(ctx, a.rt.db, i.Provider)
	if err != nil {
		return false, err
	}

	a.emit("step.started", "")
	r, u, err := generate(ctx, p, i, a.state.system, a.history, a.emit)
	if err != nil {
		return false, err
	}
	i = a.info
	i.Usage.Input += u.Input
	i.Usage.Output += u.Output
	i.Usage.Cached += u.Cached
	i.Usage.CacheBase += u.CacheBase
	i.Usage.LastCached, i.Usage.LastCacheBase = u.Cached, u.CacheBase
	i.Usage.Context = u.Input + u.Output
	batch := []Record{r}
	for _, c := range r.Calls {
		a.emit("tool.started", c.Arguments)
		result := a.state.execute(a, c)
		batch = append(batch, result)
		a.emit("tool.finished", result.Text)
	}
	// A tool call and all its results must survive a crash together.
	i.Title = a.info.Title
	if err = a.commit(i, batch...); err != nil {
		return false, err
	}
	a.emit("step.finished", "")
	return len(r.Calls) > 0, ctx.Err()
}
