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
func (r *Runtime) Models(ctx context.Context, name string) ([]any, object, error) {
	ps, e := r.Providers(ctx)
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
		go func() { defer wg.Done(); results[i].ids, results[i].err = Models(ctx, p) }()
	}
	wg.Wait()
	var out []any
	errs := object{}
	for i, x := range results {
		if x.err != nil {
			errs[ps[i].Name] = x.err.Error()
		}
		for _, id := range x.ids {
			out = append(out, object{"provider": ps[i].Name, "id": id})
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
		v, e = r.Data(ctx, k)
	case "data.update":
		e = r.SetData(ctx, k, a[1])
	case "data.list":
		var keys []string
		keys, e = r.Keys(ctx)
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
		var raw string
		var active bool
		e = r.db.QueryRowContext(ctx, "SELECT data, EXISTS(SELECT 1 FROM locks WHERE session=id) FROM sessions WHERE id=?", k).Scan(&raw, &active)
		if e == nil {
			var s Info
			e = json.Unmarshal([]byte(raw), &s)
			s.Active = active
			v = infoTable(s)
		}
	case "session.update":
		id := str(m["id"])
		if id == "" {
			id = i.ID
		}
		e = r.update(ctx, id, Settings{Provider: str(m["provider"]), Model: str(m["model"]), Effort: str(m["effort"]), Title: str(m["title"])}, str(m["if_title"]))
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
		models, errs, err := r.Models(ctx, k)
		return pack([]any{models, errs}), err
	case "provider.list":
		var ps []Provider
		ps, e = r.Providers(ctx)
		var out []any
		for _, p := range ps {
			out = append(out, object{"name": p.Name, "protocol": p.Protocol, "url": p.URL})
		}
		v = out
	case "provider.delete":
		e = r.DeleteProvider(ctx, k)
	case "provider.create", "provider.update":
		p := Provider{Name: str(m["name"]), Protocol: str(m["protocol"]), URL: str(m["url"]), Key: str(m["key"])}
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
			if m["key"] == nil && old.URL == p.URL {
				p.Key = old.Key
			}
		}
		e = r.SaveProvider(ctx, p)
	case "llm":
		text, u, err := r.Complete(ctx, str(m["prompt"]), CompletionOptions{Images: stringsOf(items(m["images"])), Model: first(str(m["model"]), i.Model), Provider: first(str(m["provider"]), i.Provider), Effort: first(str(m["effort"]), i.Effort), System: str(m["system"])})
		return pack([]any{text, usageTable(u)}), err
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
