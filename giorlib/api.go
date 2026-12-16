package giorlib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

func infoTable(i Info) object {
	return object{"id": i.ID, "cwd": i.CWD, "provider": i.Provider, "model": i.Model, "effort": i.Effort, "title": i.Title, "active": i.Active, "created_at": i.CreatedAt, "updated_at": i.UpdatedAt, "usage": usageTable(i.Usage)}
}
func usageTable(u Usage) object {
	return object{"input": u.Input, "output": u.Output, "cached": u.Cached}
}
func stringsOf(a []any) []string {
	var out []string
	for _, x := range a {
		out = append(out, str(x))
	}
	return out
}
func (r *Runtime) models(ctx context.Context, name string) ([]any, object, error) {
	ps, e := r.providers(ctx)
	if e != nil {
		return nil, nil, e
	}
	type group struct {
		ids []string
		err error
	}
	results := make([]group, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		if name != "" && name != p.Name {
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); results[i].ids, results[i].err = models(ctx, p) }()
	}
	wg.Wait()
	var out []any
	errs := object{}
	for i, x := range results {
		if x.err != nil {
			errs[ps[i].Name] = x.err.Error()
		}
		for _, id := range x.ids {
			m := object{"provider": ps[i].Name, "id": id, "name": id}
			for k, v := range ps[i].Models[id] {
				m[k] = v
			}
			out = append(out, m)
		}
	}
	return out, errs, ctx.Err()
}
func api(c CallContext, name string, a []any) (object, error) {
	ctx, r := c.Context, c.Runtime
	a = append(a, nil, nil)
	k := str(a[0])
	m := obj(a[0])
	var i Info
	if c.Session != nil {
		i = *c.Session
	}
	var v any
	var e error
	switch name {
	case "data.get":
		v, e = r.data(ctx, k)
	case "data.update":
		e = r.setData(ctx, k, a[1])
	case "data.list":
		var keys []string
		keys, e = r.keys(ctx)
		var out []any
		for _, s := range keys {
			out = append(out, s)
		}
		v = out
	case "session.get":
		if k == "" {
			k = i.ID
		}
		if k == "" {
			break
		}
		s, err := r.info(ctx, k)
		e = err
		if err == nil {
			v = infoTable(s)
		}
	case "session.update":
		id := str(m["id"])
		if id == "" {
			id = i.ID
		}
		e = r.update(ctx, id, settings{Provider: str(m["provider"]), Model: str(m["model"]), Effort: str(m["effort"]), Title: str(m["title"])}, str(m["if_title"]))
		if e == nil && c.Session != nil && i.ID == id {
			updated, err := r.info(ctx, id)
			if err != nil {
				return nil, err
			}
			*c.Session = updated
		}
	case "session.list":
		var rows []Info
		rows, e = r.Sessions(ctx)
		var out []any
		for _, s := range rows {
			if m["all"] == true || s.CWD == i.CWD {
				out = append(out, infoTable(s))
			}
		}
		v = out
	case "models":
		models, errs, err := r.models(ctx, k)
		return pack([]any{models, errs}), err
	case "provider.list":
		var ps []provider
		ps, e = r.providers(ctx)
		var out []any
		for _, p := range ps {
			models := object{}
			for id, m := range p.Models {
				models[id] = m
			}
			out = append(out, object{"name": p.Name, "protocol": p.Protocol, "url": p.URL, "models": models, "discover": p.Discover == nil || *p.Discover})
		}
		v = out
	case "provider.delete":
		e = r.deleteProvider(ctx, k)
	case "provider.create", "provider.update":
		p := provider{Name: str(m["name"]), Protocol: str(m["protocol"]), URL: str(m["url"]), Key: str(m["key"])}
		if name == "provider.update" {
			old, err := lookupProvider(ctx, r.db, p.Name)
			if err != nil {
				return nil, err
			}
			if p.Protocol == "" {
				p.Protocol = old.Protocol
			}
			if p.URL == "" {
				p.URL = old.URL
			}
			p.Models, p.Discover = old.Models, old.Discover
			if old.URL == p.URL {
				p.Headers = old.Headers
			}
			if m["key"] == nil && old.URL == p.URL {
				p.Key = old.Key
			}
		}
		if e = providerOptions(&p, m); e == nil {
			e = r.saveProvider(ctx, p)
		}
	case "llm":
		text, u, err := r.complete(ctx, str(m["prompt"]), completionOptions{Images: stringsOf(items(m["images"])), Model: first(str(m["model"]), i.Model), Provider: first(str(m["provider"]), i.Provider), Effort: first(str(m["effort"]), i.Effort), System: str(m["system"])})
		return pack([]any{text, usageTable(u)}), err
	case "settings":
		g := r.registry
		for key, x := range m {
			switch key {
			case "output_size":
				n, ok := x.(int64)
				if !ok || n <= 0 {
					return nil, errors.New("output_size must be a positive integer")
				}
				g.outputSize.Store(n)
			default:
				return nil, fmt.Errorf("unknown setting %q", key)
			}
		}
		v = object{"output_size": g.outputLimit()}
	case "log":
		r.report(fmt.Errorf("%s: %s", c.Package, k))
	default:
		e = errors.New("unknown API method")
	}
	return pack([]any{v}), e
}
func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func providerOptions(p *provider, m object) error {
	if d, ok := m["discover"]; ok {
		v, ok := d.(bool)
		if !ok {
			return errors.New("discover must be boolean")
		}
		p.Discover = &v
	}
	if h, ok := m["headers"]; ok {
		if obj(h) == nil {
			return errors.New("expected headers table")
		}
		p.Headers = map[string]string{}
		for k, v := range obj(h) {
			s, ok := v.(string)
			if !ok || k == "" {
				return errors.New("expected string headers")
			}
			p.Headers[k] = s
		}
	}
	if models, ok := m["models"]; ok {
		if obj(models) == nil {
			return errors.New("expected models table")
		}
		p.Models = map[string]object{}
		for id, v := range obj(models) {
			if id == "" || obj(v) == nil {
				return errors.New("invalid model entry")
			}
			for key, x := range obj(v) {
				switch key {
				case "name":
					if str(x) == "" {
						return errors.New("expected model name")
					}
				case "context":
					if n, ok := x.(int64); !ok || n <= 0 {
						return errors.New("expected positive context size")
					}
				case "price":
					if obj(x) == nil {
						return errors.New("expected prices table")
					}
					for k, y := range obj(x) {
						switch k {
						case "input", "output", "cache_read", "cache_write":
						default:
							return fmt.Errorf("unknown price %q", k)
						}
						n, decimal := y.(float64)
						i, integer := y.(int64)
						if (!integer && !decimal) || n < 0 || i < 0 {
							return errors.New("invalid price")
						}
					}
				default:
					return fmt.Errorf("unknown model option %q", key)
				}
			}
			p.Models[id] = obj(v)
		}
	}
	return nil
}
func (r *Runtime) info(ctx context.Context, id string) (Info, error) {
	r.mu.Lock()
	s, ok := r.drafts[id]
	r.mu.Unlock()
	if ok {
		return s, nil
	}
	var raw []byte
	var active bool
	err := r.db.QueryRowContext(ctx, "SELECT data, EXISTS(SELECT 1 FROM locks WHERE session=id) FROM sessions WHERE id=?", id).Scan(&raw, &active)
	if err == nil {
		err = json.Unmarshal(raw, &s)
		s.Active = active
	}
	return s, err
}
