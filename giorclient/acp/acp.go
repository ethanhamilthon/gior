// Package acp implements ACP v1 over newline-delimited JSON-RPC.
package acp

import (
	"context"

	"encoding/json"
	"errors"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type object = map[string]any
type request struct {
	JSONRPC string
	ID      json.RawMessage
	Method  string
	Params  struct {
		SessionID, CWD, ConfigID, Value string
		Prompt                          []struct {
			Type, Text, Data, URI string
			Resource              struct{ URI, Text, Blob, MimeType string }
		}
	}
}

func Serve(ctx context.Context, o client.Options, in io.Reader, out io.Writer) error {
	enc := json.NewEncoder(out)
	var mu sync.Mutex
	send := func(v object) error { mu.Lock(); defer mu.Unlock(); v["jsonrpc"] = "2.0"; return enc.Encode(v) }
	o.Mode = "acp"
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var cat catalog
	o.Module = g.Module{}
	cat.bind(o.Module)
	for _, k := range []string{"pick", "ask", "append_input"} {
		o.Module[k] = func(g.CallContext, []any) (any, error) { return nil, nil }
	}
	o.Module["render"] = func(cc g.CallContext, a []any) (any, error) {
		if cc.Session == nil || len(a) == 0 {
			return nil, nil
		}
		return nil, send(notification(cc.Session.ID, chunk("agent_message_chunk", str(a[0]))))
	}
	o.Module["notify"] = func(cc g.CallContext, a []any) (any, error) {
		if len(a) == 0 {
			return nil, nil
		}
		return o.Module["render"](cc, []any{"-- " + str(a[0])})
	}
	wire := client.NewWire(ctx, in, send, &o)
	var c *client.Client
	var e error
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
		if c != nil {
			c.Close()
		}
	}()
	commands := map[string]g.Command{}
	var available []object
	// Hosts can launch the agent outside the project. Bind the workspace before
	// loading project plugins or creating any session, not during initialize.
	open := func(dir string) error {
		if c != nil {
			return nil
		}
		if o.CWD == "" && dir != "" {
			if !filepath.IsAbs(dir) {
				return errors.New("expected absolute workspace path")
			}
			o.CWD = dir
		}
		cl, err := client.Open(ctx, o)
		if err != nil {
			return err
		}
		if err := cat.load(ctx, cl); err != nil {
			cl.Close()
			return err
		}
		c = cl
		for _, cmd := range c.Commands() {
			if cmd.NS == "acp" {
				commands["/"+cmd.Name] = cmd
				available = append(available, object{"name": cmd.Name, "description": cmd.Desc})
			}
		}
		return nil
	}
	sessions := map[string]g.Info{}
	active := map[string]*g.Turn{}
	var state sync.Mutex
	for line := range wire.Lines {
		var req request
		if json.Unmarshal(line, &req) != nil || req.JSONRPC != "2.0" {
			if e = send(object{"id": nil, "error": object{"code": -32600, "message": "Invalid request"}}); e != nil {
				return e
			}
			continue
		}
		p := req.Params
		sid := p.SessionID
		reply := func(value any, err error) error {
			if len(req.ID) == 0 {
				return nil
			}
			if err != nil {
				return send(object{"id": req.ID, "error": object{"code": -32602, "message": err.Error()}})
			}
			return send(object{"id": req.ID, "result": value})
		}
		stream := stream{emit: func(update object) error { return send(notification(sid, update)) }}
		switch req.Method {
		case "session/set_config_option":
			if _, ok := sessions[sid]; !ok {
				e = reply(nil, errors.New("unknown session"))
			} else {
				snapshot, err := c.Get(ctx, sid)
				if err == nil {
					err = cat.set(snapshot.Info, p.ConfigID, p.Value)
				}
				if err == nil {
					snapshot, err = c.Get(ctx, sid)
				}
				e = reply(object{"configOptions": cat.options(snapshot.Info)}, err)
				if err == nil && e == nil {
					sessions[sid] = snapshot.Info
					e = stream.emit(usage(c, snapshot.Info))
				}
			}
		case "initialize":
			e = reply(object{"protocolVersion": 1, "agentCapabilities": object{"loadSession": true, "sessionCapabilities": object{"list": object{}, "resume": object{}}, "promptCapabilities": object{"image": true, "embeddedContext": true}}, "agentInfo": object{"name": "gior", "version": "0.3.0"}}, nil)
		case "session/list":
			if err := open(p.CWD); err != nil {
				e = reply(nil, err)
				break
			}
			rows, err := c.LocalSessions(ctx)
			items := []object{}
			dir, _ := filepath.EvalSymlinks(p.CWD)
			for _, row := range rows {
				if p.CWD == "" || dir == row.CWD {
					items = append(items, object{"sessionId": row.ID, "title": row.Title, "cwd": row.CWD, "updatedAt": time.Unix(0, row.UpdatedAt).UTC().Format(time.RFC3339Nano)})
				}
			}
			e = reply(object{"sessions": items}, err)
		case "session/new", "session/load", "session/resume":
			cwd, err := filepath.EvalSymlinks(p.CWD)
			if err != nil || !filepath.IsAbs(cwd) {
				e = reply(nil, errors.New("invalid workspace path"))
				break
			}
			if err = open(cwd); err != nil {
				e = reply(nil, err)
				break
			}
			if cwd != c.Options.CWD {
				e = reply(nil, errors.New("cwd must match the first workspace"))
				break
			}
			if req.Method == "session/new" {
				newOpts := o
				newOpts.ID = ""
				if err = c.Select(ctx, newOpts); err != nil {
					e = reply(nil, err)
					break
				}
				sid = c.Info().ID
				sessions[sid] = c.Info()
				e = reply(object{"sessionId": sid, "configOptions": cat.options(c.Info())}, nil)
			} else {
				s, err := c.Get(ctx, sid)
				if err != nil {
					e = reply(nil, err)
					break
				}
				sessions[sid] = s.Info
				if req.Method == "session/load" {
					if err := stream.replay(s.Records); err != nil {
						return err
					}
				}
				e = reply(object{"configOptions": cat.options(s.Info)}, nil)
			}
			if e == nil {
				e = stream.emit(object{"sessionUpdate": "available_commands_update", "availableCommands": available})
				if e == nil {
					e = stream.emit(usage(c, sessions[sid]))
				}
			}
		case "session/cancel":
			state.Lock()
			if t := active[sid]; t != nil {
				t.Stop()
			}
			state.Unlock()
			e = reply(nil, nil)
		case "session/prompt":
			i, ok := sessions[sid]
			if !ok {
				e = reply(nil, errors.New("unknown session"))
				break
			}
			var input g.Input
			var text strings.Builder
			for _, b := range p.Prompt {
				switch b.Type {
				case "text":
					text.WriteString(b.Text)
				case "resource_link":
					text.WriteString("\n" + b.URI + "\n")
				case "resource":
					text.WriteString("\n" + b.Resource.URI + "\n" + b.Resource.Text + "\n")
					if b.Resource.Blob != "" && strings.HasPrefix(b.Resource.MimeType, "image/") {
						input.Images = append(input.Images, b.Resource.Blob)
					}
				case "image":
					input.Images = append(input.Images, b.Data)
				}
			}
			input.Text = text.String()
			if cmd, ok := commands[strings.TrimSpace(input.Text)]; ok && len(p.Prompt) == 1 && p.Prompt[0].Type == "text" {
				e = reply(object{"stopReason": "end_turn"}, cmd.Run(sid).Wait())
				break
			}
			opts := g.TurnOptions{SessionID: i.ID, Input: input}
			t, err := c.Turn(ctx, opts)
			if err != nil {
				e = reply(nil, err)
				break
			}
			i.ID = t.SessionID()
			sessions[sid] = i
			state.Lock()
			active[sid] = t
			state.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				reason := "end_turn"
				var failure error
				for ev := range t.Event() {
					if err := stream.event(ev); err != nil {
						failure = err
						t.Stop()
					}
					switch ev.Kind {
					case "error":
						failure = errors.New(ev.Text)
					case "step.finished":
						if ev.Usage != nil {
							i.Usage = *ev.Usage
							if err := stream.emit(usage(c, i)); err != nil {
								failure = err
								t.Stop()
							}
						}
					case "turn.finished":
						if ev.Text == "stopped" {
							reason = "cancelled"
						}
					}
				}
				state.Lock()
				if active[sid] == t {
					delete(active, sid)
				}
				state.Unlock()
				reply(object{"stopReason": reason}, failure)
			}()
		default:
			if len(req.ID) > 0 {
				e = send(object{"id": req.ID, "error": object{"code": -32601, "message": "Method not found"}})
			}
		}
		if e != nil {
			return e
		}
	}
	return wire.Err
}
func str(a any) string { s, _ := a.(string); return s }
func notification(id string, update object) object {
	return object{"method": "session/update", "params": object{"sessionId": id, "update": update}}
}
func chunk(kind, text string) object {
	return object{"sessionUpdate": kind, "content": object{"type": "text", "text": text}}
}
