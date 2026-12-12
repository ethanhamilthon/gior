package giorlib

import (
	"context"
	"sync"
	"time"
)

// Only the agent emits notifications. The consumer never holds the queue
// lock while waiting for Lua or running plugin code.
type dispatcher struct {
	mu     sync.Mutex
	queue  []map[string]any
	wake   chan struct{}
	vm     chan struct{}
	owners sync.WaitGroup
	cancel context.CancelFunc
	status any
}

func (t *tools) enqueue(i Info, busy bool, e Event) {
	event := map[string]any{"kind": e.Kind, "session_id": i.ID, "turn_id": e.TurnID, "text": e.Text, "old": e.Old, "new": e.New, "automatic": e.Automatic}
	if e.Kind == "startup.finished" {
		event["status"] = t.status
		t.status = nil
	}
	if e.Kind != "session.closed" && e.Kind != "app.quit" {
		session := infoTable(i, busy)
		session["resumed"] = t.resumed
		event["session"] = session
	}
	t.mu.Lock()
	t.queue = append(t.queue, event)
	t.mu.Unlock()
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

func (t *tools) call(ctx context.Context, code string, args ...any) (any, error) {
	select {
	case t.vm <- struct{}{}:
		defer func() { <-t.vm }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.plugins.Run(ctx, code, args...)
}

func (t *tools) start(i Info) {
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.wake = make(chan struct{}, 1)
	t.enqueue(i, false, Event{Kind: "startup.finished"})
	t.owners.Add(1)
	go func() {
		defer t.owners.Done()
		for ctx.Err() == nil {
			t.mu.Lock()
			if len(t.queue) == 0 {
				t.mu.Unlock()
				select {
				case <-ctx.Done():
					return
				case <-t.wake:
					continue
				}
			}
			event := t.queue[0]
			t.queue[0] = nil
			t.queue = t.queue[1:]
			t.mu.Unlock()
			if _, err := t.call(ctx, "notify(...)", event); err != nil {
				t.log(err.Error())
			}
			if event["kind"] == "app.quit" {
				return
			}
		}
	}()
}

func (t *tools) shutdown() {
	defer t.cancel()
	done := make(chan struct{})
	// A native callback may outlive Close. Only the last owner can release Lua.
	go func() {
		t.owners.Wait()
		t.close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.cancel()
		t.mu.Lock()
		t.queue = nil
		t.mu.Unlock()
		t.log("plugin shutdown timed out; pending notifications discarded")
	}
}

// Run result-bearing Lua calls off the agent worker. While waiting, serve
// only plugin writes (not another external command that could reenter Lua).
func awaitLua[T any](a *Agent, fn func() (T, error)) (T, error) {
	type response struct {
		value T
		err   error
	}
	result := make(chan response, 1)
	a.tools.owners.Add(1)
	go func() {
		defer a.tools.owners.Done()
		value, err := fn()
		result <- response{value, err}
	}()
	for {
		select {
		case resp := <-result:
			return resp.value, resp.err
		case <-a.ctx.Done():
			var zero T
			return zero, ErrClosed
		case cmd := <-a.writes:
			a.handle(cmd)
		}
	}
}

func (a *Agent) handle(cmd command) {
	cmd.done <- cmd.fn()
}

func (a *Agent) pluginUpdate(ctx context.Context, s Settings, expected string) error {
	cmd := command{func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if expected != "" && a.Info().Title != expected {
			return nil
		}
		_, err := a.apply(s)
		return err
	}, make(chan error, 1)}
	return a.submit(ctx, a.writes, cmd)
}

func (a *Agent) session() any {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	info := infoTable(a.info, a.busy)
	info["resumed"] = a.tools.resumed
	return info
}
