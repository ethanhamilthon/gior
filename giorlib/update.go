package giorlib

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

func (a *Agent) Update(ctx context.Context, s Settings) error {
	fn := func() error { _, err := a.apply(s); return err }
	if s.Provider != "" || s.Model != "" || s.Effort != "" {
		return a.idle(ctx, fn)
	}
	return a.command(ctx, fn)
}
func (a *Agent) apply(s Settings) (any, error) {
	a.mu.Lock()
	busy := a.busy
	a.mu.Unlock()
	if busy && (s.Provider != "" || s.Model != "" || s.Effort != "") {
		return nil, ErrBusy
	}
	before := a.Info()
	i := before
	for _, v := range []string{s.Provider, s.Model, s.Title, s.Effort} {
		if v != "" && (strings.TrimSpace(v) == "" || !utf8.ValidString(v) || strings.ContainsRune(v, 0)) {
			return nil, errors.New("invalid session setting")
		}
	}
	if s.Provider != "" && s.Provider != i.Provider {
		i.Provider = s.Provider
		i.Model = ""
		i.Effort = ""
	}
	if s.Model != "" {
		i.Model = s.Model
	}
	if s.Title != "" {
		i.Title = s.Title
	}
	if s.Effort != "" {
		i.Effort = s.Effort
	}
	if before != i {
		if err := a.commit(i); err != nil {
			return nil, err
		}
		a.changes(before, i, false)
	}
	return infoTable(i, busy), nil
}
func (a *Agent) changes(old, i Info, auto bool) {
	if old == i {
		return
	}
	for _, f := range [][3]string{{"provider", old.Provider, i.Provider}, {"model", old.Model, i.Model}, {"effort", old.Effort, i.Effort}, {"title", old.Title, i.Title}} {
		if f[1] != f[2] {
			a.notices = append(a.notices, Event{Kind: "update." + f[0], SessionID: i.ID, TurnID: a.turn, Old: f[1], New: f[2], Automatic: auto})
		}
	}
	a.notices = append(a.notices, Event{Kind: "session.updated", SessionID: i.ID, TurnID: a.turn})
}

// Only the transport waits off-worker. Serialize all mutations and Lua
// callbacks here, even when a provider stalls or is backing off.
func (a *Agent) stream(ctx context.Context, p Provider, i Info) (r Record, u Usage, err error) {
	type delta struct{ k, v string }
	ch := make(chan delta)
	go func() {
		defer close(ch)
		r, u, err = generate(ctx, p, i, a.tools.system, a.history, func(k, v string) { ch <- delta{k, v} })
	}()
	for {
		select {
		case cmd := <-a.commands:
			problem := cmd.fn()
			a.drain()
			cmd.done <- problem
		case d, ok := <-ch:
			if !ok {
				return
			}
			a.emit(d.k, d.v)
		}
	}
}
