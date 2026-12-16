package client

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	g "github.com/ethanhamilthon/gior/giorlib"
)

// A session survives turn boundaries, but never a client restart. Only the
// transport owning the event stream starts turns or consumes wakeups.
type TaskSession struct {
	c       *Client
	id      string
	mu      sync.Mutex
	turn    *g.Turn
	jobs    []*task
	wake    chan struct{}
	running int
	stopped bool
	closed  bool
	workers sync.WaitGroup
}
type task struct {
	id               int
	op, status       string
	cancel           context.CancelFunc
	done             chan struct{}
	result           any
	err              error
	pending, waiting bool
}

func (c *Client) Tasks(id string) *TaskSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.jobs[id]
	if s == nil {
		s = &TaskSession{c: c, id: id, wake: make(chan struct{}, 1), closed: c.closed}
		c.jobs[id] = s
	}
	return s
}

func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	var sessions []*TaskSession
	for _, s := range c.jobs {
		sessions = append(sessions, s)
	}
	c.mu.Unlock()
	for _, s := range sessions {
		s.mu.Lock()
		s.closed = true
		s.stop()
		s.mu.Unlock()
	}
	for _, s := range sessions {
		s.workers.Wait()
	}
	return c.Runtime.Close()
}

func (s *TaskSession) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *TaskSession) Wake() <-chan struct{} { s.mu.Lock(); defer s.mu.Unlock(); return s.wake }
func (s *TaskSession) Running() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// finishedWork checks both states under the same lock: a worker can finish
// between Resume and this check while the transport is idle.
func (s *TaskSession) finishedWork() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return true, context.Canceled
	}
	return s.running == 0 && !slices.ContainsFunc(s.jobs, func(j *task) bool { return j.pending }), nil
}

func (s *TaskSession) Stop() { s.mu.Lock(); defer s.mu.Unlock(); s.stop() }
func (s *TaskSession) stop() {
	s.stopped = true
	if s.turn != nil {
		s.turn.Stop()
	}
	for _, j := range s.jobs {
		j.pending = false
		if j.status == "running" && j.cancel != nil {
			j.cancel()
		}
	}
	s.signal()
}

func (s *TaskSession) Start(ctx context.Context, in g.Input) (*g.Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.start(ctx, in)
	if err == nil {
		// An explicit prompt supersedes any idle RPC follower. Pending results
		// stay with the session, not the old event stream.
		s.stopped = false
		close(s.wake)
		s.wake = make(chan struct{}, 1)
		s.signal()
	}
	return t, err
}

func (s *TaskSession) start(ctx context.Context, in g.Input) (*g.Turn, error) {
	if s.closed {
		return nil, g.ErrClosed
	}
	t, err := s.c.Turn(ctx, g.TurnOptions{SessionID: s.id, Input: in})
	if err == nil {
		s.turn = t
	}
	return t, err
}

func (s *TaskSession) Steer(in g.Input) (*g.Steering, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn == nil {
		return nil, g.ErrClosed
	}
	return s.turn.Steer(in)
}

// A completion racing the last step can no longer steer. Leave it pending
// until the transport has consumed turn.finished and can start a fresh turn.
func (s *TaskSession) Resume(ctx context.Context, wake <-chan struct{}) (*g.Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wake != wake || s.closed || s.stopped || ctx.Err() != nil {
		return nil, nil
	}
	var lines []string
	for _, j := range s.jobs {
		if j.pending {
			lines = append(lines, fmt.Sprintf("Background task #%d (%s) %s. Use wait(%d) for the result.", j.id, j.op, j.status, j.id))
		}
	}
	if len(lines) == 0 {
		return nil, nil
	}
	in := g.Input{Text: Hidden(strings.Join(lines, "\n"))}
	var next *g.Turn
	var err error
	if s.turn != nil {
		if _, err = s.turn.Steer(in); err != nil {
			return nil, nil
		}
	} else {
		next, err = s.start(ctx, in)
	}
	if err == nil {
		for _, j := range s.jobs {
			j.pending = false
		}
	}
	return next, err
}

func (s *TaskSession) Finished(t *g.Turn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn == t {
		s.turn = nil
		s.signal()
	}
}

// Follow keeps ACP updates inside the original prompt and streams every RPC
// turn independently. An explicit new prompt takes over the session wakeups.
func (s *TaskSession) Follow(ctx context.Context, t *g.Turn, emit func(g.Event) error) error {
	s.mu.Lock()
	wake := s.wake
	if s.turn != t {
		wake = nil
	}
	s.mu.Unlock()
	events := t.Event()
	var failure error
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				s.Finished(t)
				events = nil
				if failure != nil || wake == nil {
					return failure
				}
				continue
			}
			if err := emit(ev); err != nil {
				failure = err
				t.Stop()
			}
		case _, ok := <-wake:
			if !ok {
				if events == nil {
					return nil
				}
				wake = nil
				continue
			}
			next, err := s.Resume(ctx, wake)
			if err != nil {
				return err
			}
			if next != nil {
				t = next
				events = t.Event()
			}
			if events == nil {
				if done, err := s.finishedWork(); done {
					return err
				}
			}
		case <-ctx.Done():
			s.Stop()
			return ctx.Err()
		}
	}
}

func (c *Client) taskModule(m g.Module) {
	for _, name := range []string{"spawn", "tasks", "wait", "cancel"} {
		m[name] = func(cc g.CallContext, args []any) (any, error) {
			if cc.Session == nil || cc.Turn == nil {
				return nil, errors.New("tasks require a live turn")
			}
			s := c.Tasks(cc.Session.ID)
			switch name {
			case "spawn":
				if len(args) == 0 || (len(args) < 2 && args[0] != "ls") {
					return nil, errors.New("spawn expects an operation and arguments")
				}
				op, _ := args[0].(string)
				if !slices.Contains([]string{"sh", "grep", "glob", "ls", "read"}, op) ||
					slices.Contains(c.Options.ExcludeBuiltins, op) || slices.Contains(c.Options.ExcludeBuiltins, "spawn") {
					return nil, fmt.Errorf("cannot spawn %q", op)
				}
				id, err := s.spawn(cc, args)
				if err == nil {
					cc.Publish("note", "spawn")
				}
				return id, err
			case "tasks":
				s.mu.Lock()
				defer s.mu.Unlock()
				list := make([]any, 0, len(s.jobs))
				for _, j := range s.jobs {
					list = append(list, object{"id": j.id, "op": j.op, "status": j.status})
				}
				return list, nil
			default:
				if len(args) != 1 {
					return nil, fmt.Errorf("%s expects a task ID", name)
				}
				id, _ := args[0].(int64)
				return s.access(cc.Context, id, name)
			}
		}
	}
}

func (s *TaskSession) spawn(cc g.CallContext, args []any) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.closed || s.turn != cc.Turn || cc.Context.Err() != nil {
		return 0, g.ErrClosed
	}
	if s.running >= 32 {
		return 0, errors.New("too many running tasks (limit 32)")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &task{id: len(s.jobs) + 1, op: args[0].(string), status: "running", cancel: cancel, done: make(chan struct{})}
	s.jobs = append(s.jobs, j)
	s.running++
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		defer cancel()
		v, err := background(ctx, s.c.Options.CWD, args)
		s.mu.Lock()
		j.result, j.err = v, err
		shell, _ := v.(object)
		switch {
		case ctx.Err() != nil:
			j.status = "cancelled"
			j.err = ctx.Err()
		case err != nil:
			j.status = "failed"
		case j.op == "sh" && shell["code"] != 0:
			j.status = "failed"
		default:
			j.status = "done"
		}
		j.cancel = nil
		s.running--
		close(j.done)
		j.pending = j.status != "cancelled" && !j.waiting
		if !j.pending {
			s.signal()
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		// Give parallel completions a short window to share one input.
		time.Sleep(30 * time.Millisecond)
		s.mu.Lock()
		s.signal()
		s.mu.Unlock()
	}()
	return j.id, nil
}

// Unlike synchronous calls this goroutine is outside the Lua host's panic guard.
func background(ctx context.Context, cwd string, args []any) (result any, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%v", v)
		}
	}()
	t := tools{cwd: cwd}
	return t.host(ctx, args)
}

func (s *TaskSession) access(ctx context.Context, id int64, name string) (any, error) {
	s.mu.Lock()
	if id < 1 || id > int64(len(s.jobs)) {
		s.mu.Unlock()
		return nil, errors.New("unknown task")
	}
	j := s.jobs[id-1]
	if name == "cancel" {
		defer s.mu.Unlock()
		if j.status != "running" || j.cancel == nil {
			return false, nil
		}
		j.cancel()
		j.cancel = nil
		return true, nil
	}
	j.waiting = true
	j.pending = false
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-j.done:
		return j.result, j.err
	}
}
