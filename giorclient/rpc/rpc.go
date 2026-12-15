package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"github.com/ethanhamilthon/gior/giorclient/client"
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
	turns  map[string]*g.Turn
	ctx    context.Context
	opts   client.Options
	a      *client.Client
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

func Serve(ctx context.Context, o client.Options, in io.Reader, out io.Writer) error {
	s := rpcServer{turns: map[string]*g.Turn{}, ctx: ctx, opts: o, enc: json.NewEncoder(out)}
	o.Mode = "rpc"
	o.Module = g.Module{"emit": func(c g.CallContext, a []any) (any, error) {
		return nil, s.send(map[string]any{"jsonrpc": "2.0", "method": a[0], "params": a[1]})
	}}
	a, e := client.Open(ctx, o)
	if e != nil {
		return e
	}
	s.a = a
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
	ctx := s.ctx
	var p struct {
		Images                                                                  []string
		ID, CWD, Provider, Model, Effort, Title, Text, Name, Protocol, URL, Key string
	}
	if len(r.Params) > 0 {
		if err := json.Unmarshal(r.Params, &p); err != nil {
			return nil, err
		}
	}
	provider := g.Provider{Name: p.Name, URL: p.URL, Protocol: p.Protocol, Key: p.Key}
	switch r.Method {
	case "listSessions":
		return s.a.LocalSessions(ctx)
	case "getSession":
		return s.a.Get(ctx, p.ID)
	case "listProviders":
		ps, err := s.a.Providers(ctx)
		for i := range ps {
			ps[i].Key = ""
			ps[i].Headers = nil
		}
		return ps, err
	case "listPlugins":
		return s.a.Plugins(), nil
	case "saveProvider":
		return nil, s.a.SaveProvider(ctx, provider)
	case "deleteProvider":
		return nil, s.a.DeleteProvider(ctx, p.Name)
	case "models":
		if p.Name == "" && p.URL == "" {
			ms, errs, e := s.a.Models(ctx, "")
			return map[string]any{"models": ms, "errors": errs}, e
		}
		if p.URL == "" && p.Name != "" {
			ps, err := s.a.Providers(ctx)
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
	case "reload":
		return nil, s.a.Reload(ctx)
	case "start":
		if p.CWD != "" && p.CWD != s.a.Options.CWD {
			return nil, errors.New("different cwd")
		}
		if e := s.a.Select(ctx, client.Options{ID: p.ID, Provider: p.Provider, Model: p.Model, Effort: p.Effort}); e != nil {
			return nil, e
		}
		return s.a.Info(), nil
	case "info":
		s.a.Refresh(ctx)
		return s.a.Info(), nil
	case "prompt", "turn":
		var t *g.Turn
		var e error
		in := g.Input{Text: p.Text, Images: p.Images}
		if r.Method == "turn" {
			t, e = s.a.Turn(ctx, g.TurnOptions{SessionID: p.ID, CWD: s.a.Options.CWD, Model: p.Model, Provider: p.Provider, Effort: p.Effort, Input: in})
		} else {
			t, e = s.a.Prompt(ctx, in)
		}
		if e != nil {
			return nil, e
		}
		id := t.SessionID()
		s.mu.Lock()
		s.turns[id] = t
		s.mu.Unlock()
		s.events.Add(1)
		go func() {
			defer s.events.Done()
			defer func() {
				s.mu.Lock()
				if s.turns[id] == t {
					delete(s.turns, id)
				}
				s.mu.Unlock()
			}()
			for ev := range t.Event() {
				if s.send(map[string]any{"jsonrpc": "2.0", "method": "event", "params": ev}) != nil {
					t.Stop()
				}
			}
		}()
		return map[string]any{"ID": id}, nil
	case "stop", "steer":
		if p.ID == "" {
			p.ID = s.a.Info().ID
		}
		s.mu.Lock()
		t := s.turns[p.ID]
		s.mu.Unlock()
		if t == nil {
			return nil, g.ErrClosed
		}
		if r.Method == "stop" {
			t.Stop()
			return nil, nil
		}
		return nil, t.Steer(g.Input{Text: p.Text, Images: p.Images})
	case "update":
		return nil, s.a.Change(ctx, g.Settings{Title: p.Title, Provider: p.Provider, Model: p.Model, Effort: p.Effort})
	case "close":
		s.a.Stop()
		return nil, nil
	}
	return nil, errMethod
}
