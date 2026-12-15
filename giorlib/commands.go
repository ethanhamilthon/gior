package giorlib

import (
	"context"
	"slices"
)

type Command struct {
	NS   string `json:"ns"`
	Name string `json:"name"`
	Desc string `json:"desc"`
	b    binding
}
type Execution struct {
	cancel context.CancelFunc
	done   chan struct{}
	start  chan struct{}
	err    error
}

func (e *Execution) Stop()       { e.cancel() }
func (e *Execution) Wait() error { <-e.done; return e.err }
func (r *Runtime) Commands() []Command {
	r.mu.Lock()
	g := r.registry
	r.mu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.commands)
}
func (c Command) Run(sessionID string) *Execution {
	g := c.b.p.reg
	r := g.rt
	ctx, cancel := context.WithCancel(context.Background())
	e := &Execution{cancel: cancel, done: make(chan struct{}), start: make(chan struct{})}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || g != r.registry || r.loading {
		e.err = ErrClosed
		if r.loading {
			e.err = ErrBusy
		}
		cancel()
		close(e.done)
		return e
	}
	if len(r.queue) == 0 {
		close(e.start)
	}
	r.queue = append(r.queue, e)
	go func() {
		select {
		case <-e.start:
		case <-ctx.Done():
		}
		if ctx.Err() == nil {
			cc := CallContext{Context: ctx, Runtime: r}
			if sessionID != "" {
				var i Info
				i, e.err = r.info(ctx, sessionID)
				cc.Session = &i
			}
			if e.err == nil {
				_, e.err = c.b.invoke(cc, nil)
			}
		}
		if ctx.Err() != nil {
			e.err = ctx.Err()
		}
		cancel()
		r.mu.Lock()
		defer r.mu.Unlock()
		idx := slices.Index(r.queue, e)
		r.queue = slices.Delete(r.queue, idx, idx+1)
		if idx == 0 && len(r.queue) > 0 {
			close(r.queue[0].start)
		}
		close(e.done)
	}()
	return e
}
func (r *Runtime) drain() {
	r.mu.Lock()
	queue := slices.Clone(r.queue)
	for _, e := range queue {
		e.Stop()
	}
	r.mu.Unlock()
	for _, e := range queue {
		e.Wait()
	}
}
