package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"io"
	"strings"
	"sync"
	"sync/atomic"
)

// Wire routes replies independently of the request loop, including during init.
type Wire struct {
	Lines chan []byte
	Err   error

	done    chan struct{}
	pending sync.Map
	serial  chan struct{}
	seq     atomic.Uint64
	send    func(map[string]any) error
}
type response struct {
	Method string
	ID     string
	Result any
	Error  *struct{ Message string }
}

func NewWire(ctx context.Context, in io.Reader, send func(map[string]any) error, o *Options) *Wire {
	w := &Wire{Lines: make(chan []byte, 64), done: make(chan struct{}), serial: make(chan struct{}, 1), send: send}
	if o.Mode == "rpc" {
		o.Module = g.Module{}
		for _, op := range []string{"ask", "pick", "render", "notify", "pin", "append_input"} {
			o.Module[op] = func(c g.CallContext, args []any) (any, error) { return w.invoke(c, op, args) }
		}
	}
	go func() {
		defer close(w.Lines)
		defer close(w.done)
		s := bufio.NewScanner(in)
		s.Buffer(nil, 16<<20)
		for s.Scan() {
			var r response
			if json.Unmarshal(s.Bytes(), &r) == nil && r.Method == "" && len(r.ID) > 0 {
				if v, ok := w.pending.LoadAndDelete(r.ID); ok {
					v.(chan response) <- r
					continue
				}
				if strings.HasPrefix(r.ID, "client-") {
					continue
				}
			}
			select {
			case w.Lines <- append([]byte(nil), s.Bytes()...):
			case <-ctx.Done():
				return
			default:
				w.Err = errors.New("too many pending requests")
				return
			}
		}
		w.Err = s.Err()
	}()
	return w
}
func (w *Wire) invoke(c g.CallContext, op string, args []any) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("expected text")
	}
	params := map[string]any{}
	if c.Session != nil {
		params["sessionId"] = c.Session.ID
	}
	msg := map[string]any{"jsonrpc": "2.0", "method": "client." + op, "params": params}
	switch op {
	case "render":
		params["markdown"] = args[0]
		return nil, w.send(msg)
	case "pin":
		params["type"], params["text"] = args[0], args[1]
		return nil, w.send(msg)
	case "notify":
		params["text"] = args[0]
		return nil, w.send(msg)
	case "append_input":
		params["text"] = args[0]
		if len(args) > 1 {
			params["opts"] = args[1]
		}
		return nil, w.send(msg)
	case "pick":
		if len(args) < 2 {
			return nil, errors.New("missing options")
		}
		params["options"] = args[1]
	}
	params["title"] = args[0]
	ctx := c.Context
	select {
	case w.serial <- struct{}{}:
		defer func() { <-w.serial }()
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-w.done:
		return nil, io.EOF
	}
	id := fmt.Sprintf("client-%d", w.seq.Add(1))
	msg["id"] = id
	ch := make(chan response, 1)
	w.pending.Store(id, ch)
	defer w.pending.Delete(id)
	if err := w.send(msg); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		if r.Error != nil {
			return nil, errors.New(r.Error.Message)
		}
		if r.Result == nil {
			return nil, nil
		}
		if op == "pick" {
			n, ok := r.Result.(float64)
			opts, _ := args[1].([]any)
			if !ok || n < 1 || n > float64(len(opts)) || float64(int(n)) != n {
				return nil, errors.New("invalid selection")
			}
			return int(n), nil
		}
		if _, ok := r.Result.(string); !ok {
			return nil, errors.New("expected string")
		}
		return r.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-w.done:
		return nil, io.EOF
	}
}
