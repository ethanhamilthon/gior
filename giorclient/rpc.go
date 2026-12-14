package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	g "github.com/ethanhamilthon/gior/giorlib"
	"io"
	"sync"
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
type rpcServer struct {
	ctx    context.Context
	opts   g.Options
	a      *g.Agent
	mu     sync.Mutex
	enc    *json.Encoder
	events sync.WaitGroup
}

func (s *rpcServer) send(v any) error { s.mu.Lock(); defer s.mu.Unlock(); return s.enc.Encode(v) }
func (s *rpcServer) close() {
	if s.a != nil {
		s.a.Close()
		s.events.Wait()
		s.a = nil
	}
}

// The decoder has already validated the JSON syntax.
func validID(id json.RawMessage) bool {
	if len(id) == 0 {
		return true
	}
	c := id[0]
	return c == '"' || c == 'n' || c == '-' || c >= '0' && c <= '9'
}

func serve(ctx context.Context, o g.Options, in io.Reader, out io.Writer) error {
	s := rpcServer{ctx: ctx, opts: o, enc: json.NewEncoder(out)}
	defer s.close()
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 16<<20)
	for lines.Scan() {
		var r request
		var result any
		var err error
		code := -32000
		switch {
		case !json.Valid(lines.Bytes()):
			code = -32700
			err = errors.New("parse error")
		case json.Unmarshal(lines.Bytes(), &r) != nil || r.JSONRPC != "2.0" || r.Method == "" || !validID(r.ID):
			r.ID = nil
			code = -32600
			err = errors.New("invalid request")
		default:
			if len(r.Params) > 0 && r.Params[0] != '{' {
				code, err = -32602, errors.New("expected named params")
			} else {
				result, err = s.call(r)
			}
			if len(r.ID) == 0 {
				continue
			}
			if errors.Is(err, errMethod) {
				code = -32601
			}
			var bad *json.UnmarshalTypeError
			if errors.As(err, &bad) {
				code = -32602
			}
		}
		msg := map[string]any{"jsonrpc": "2.0", "id": r.ID}
		if err != nil {
			msg["error"] = rpcError{code, err.Error()}
		} else {
			msg["result"] = result
		}
		if err = s.send(msg); err != nil {
			return err
		}
	}
	return lines.Err()
}

var errMethod = errors.New("method not found")

func (s *rpcServer) call(r request) (any, error) {
	ctx, home := s.ctx, s.opts.Home
	var p struct{ ID, CWD, Provider, Model, Effort, Title, Text, Name, Protocol, URL, Key string }
	if len(r.Params) > 0 {
		if err := json.Unmarshal(r.Params, &p); err != nil {
			return nil, err
		}
	}
	provider := g.Provider{Name: p.Name, URL: p.URL, Protocol: p.Protocol, Key: p.Key}
	switch r.Method {
	case "listSessions":
		return g.ListSessions(ctx, home)
	case "getSession":
		return g.GetSession(ctx, home, p.ID)
	case "listProviders":
		ps, err := g.ListProviders(ctx, home)
		for i := range ps {
			ps[i].Key = ""
		}
		return ps, err
	case "listPlugins":
		return g.ListPlugins(home)
	case "saveProvider":
		return nil, g.SaveProvider(ctx, home, provider)
	case "deleteProvider":
		return nil, g.DeleteProvider(ctx, home, p.Name)
	case "models":
		if p.URL == "" && p.Name != "" {
			ps, err := g.ListProviders(ctx, home)
			if err != nil {
				return nil, err
			}
			for _, saved := range ps {
				if saved.Name == p.Name {
					return g.Models(ctx, saved)
				}
			}
			return nil, errors.New("unknown provider")
		}
		return g.Models(ctx, provider)
	case "start":
		if s.a != nil {
			return nil, g.ErrBusy
		}
		o := s.opts
		if len(r.Params) > 0 {
			if err := json.Unmarshal(r.Params, &o); err != nil {
				return nil, err
			}
		}
		o.Home = home
		o.NoPlugins = o.NoPlugins || s.opts.NoPlugins
		o.ExcludeBuiltins = append(o.ExcludeBuiltins, s.opts.ExcludeBuiltins...)
		a, ch, err := g.Start(ctx, o)
		if err != nil {
			return nil, err
		}
		s.a = a
		s.events.Add(1)
		go func() {
			defer s.events.Done()
			for ev := range ch {
				if err := s.send(map[string]any{"jsonrpc": "2.0", "method": "event", "params": ev}); err != nil {
					a.Close()
					return
				}
			}
		}()
		return a.Info(), nil
	case "close":
		s.close()
		return nil, nil
	case "info", "prompt", "stop", "update", "mentions":
		if s.a == nil {
			return nil, g.ErrClosed
		}
	default:
		return nil, errMethod
	}
	switch r.Method {
	case "info":
		return s.a.Info(), nil
	case "prompt":
		return nil, s.a.Prompt(ctx, p.Text)
	case "stop":
		s.a.Stop()
		return nil, nil
	case "update":
		return nil, s.a.Update(ctx, g.Settings{Title: p.Title, Provider: p.Provider, Model: p.Model, Effort: p.Effort})
	default:
		return s.a.Mentions(ctx)
	}
}
