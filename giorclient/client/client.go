package client

import (
	"context"
	_ "embed"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

//go:embed init.lua
var startup []byte

type Options struct {
	Home, CWD, ID, Provider, Model, Effort, Mode string
	NoPlugins                                    bool
	ExcludeBuiltins                              []string
	Track                                        func(context.Context, []any) (any, error) `json:"-"`
	Source                                       string                                    `json:"-"`
	Module                                       g.Module                                  `json:"-"`
}
type Client struct {
	*g.Runtime
	Options    Options
	Local      []string
	NeedsTrust bool
	names      []string
	mu         sync.Mutex
	info       g.Info
	turn       *g.Turn
	tags       map[string]string
}

func names(dir string) ([]string, error) {
	rows, e := os.ReadDir(dir)
	if os.IsNotExist(e) {
		return nil, nil
	}
	var out []string
	for _, d := range rows {
		if !d.IsDir() {
			continue
		}
		if st, err := os.Lstat(filepath.Join(dir, d.Name(), "init.lua")); err == nil && st.Mode().IsRegular() {
			out = append(out, d.Name())
		}
	}
	return out, e
}
func load(root, name string) (g.Package, error) {
	p := g.Package{Name: name, Files: map[string][]byte{}}
	dir := os.DirFS(filepath.Join(root, name))
	e := fs.WalkDir(dir, ".", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type().IsRegular() {
			b, err := fs.ReadFile(dir, path)
			if err != nil {
				return err
			}
			p.Files[path] = b
		}
		return nil
	})
	return p, e
}
func Open(ctx context.Context, o Options) (*Client, error) {
	var e error
	if o.CWD == "" {
		o.CWD, e = os.Getwd()
		if e != nil {
			return nil, e
		}
	}
	o.CWD, e = filepath.Abs(o.CWD)
	if e != nil {
		return nil, e
	}
	o.CWD, e = filepath.EvalSymlinks(o.CWD)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(o.Home, 0700); e != nil {
		return nil, e
	}
	o.Home, e = filepath.Abs(o.Home)
	if e != nil {
		return nil, e
	}
	o.Home, e = filepath.EvalSymlinks(o.Home)
	if e != nil {
		return nil, e
	}
	r, e := g.Open(g.Options{Database: filepath.Join(o.Home, "main.db"), Diagnostic: func(e error) { fmt.Fprintln(os.Stderr, e) }})
	if e != nil {
		return nil, e
	}
	c := &Client{Runtime: r, Options: o}
	if e = c.reload(ctx, true); e != nil {
		r.Close()
		return nil, e
	}
	return c, nil
}
func (c *Client) trustKey() string { return "trust:" + c.Options.CWD }
func (c *Client) Trust(ctx context.Context, yes bool) error {
	if e := c.SetData(ctx, c.trustKey(), yes); e != nil {
		return e
	}
	return c.reload(ctx, false)
}
func (c *Client) Reload(ctx context.Context) error { return c.reload(ctx, false) }
func (c *Client) Plugins() []string                { return c.names }
func (c *Client) reload(ctx context.Context, initial bool) error {
	o := c.Options
	mode := o.Mode
	tags := map[string]string{}
	mod := maps.Clone(o.Module)
	if mod == nil {
		mod = g.Module{}
	}
	if mode == "tui" {
		mod["tag"] = func(cc g.CallContext, a []any) (any, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			tags[a[0].(string)] = a[1].(string)
			return nil, nil
		}
	}
	opts := g.ReloadOptions{Modules: map[string]g.Module{"client": common(o), mode: mod}, Packages: []g.Package{{Name: "client", Files: map[string][]byte{"init.lua": startup}}, {Name: mode, Files: map[string][]byte{"init.lua": []byte(o.Source)}}}}
	var plugins []string
	if !o.NoPlugins {
		global, local := filepath.Join(o.Home, "plugins"), filepath.Join(o.CWD, ".gior", "plugins")
		gs, e := names(global)
		if e != nil {
			return e
		}
		ls, e := names(local)
		if e != nil {
			return e
		}
		if global == local {
			ls = nil
		}
		c.Local = ls
		c.NeedsTrust = false
		if mode == "tui" && len(ls) > 0 {
			v, err := c.Data(ctx, c.trustKey())
			if err != nil {
				return err
			}
			c.NeedsTrust = v == nil
			if v != true {
				ls = nil
			}
		}
		for idx, root := range []string{global, local} {
			ns := gs
			if idx == 1 {
				ns = ls
			}
			for _, name := range ns {
				if idx == 0 && slices.Contains(ls, name) {
					continue
				}
				p, e := load(root, name)
				if e != nil {
					return e
				}
				p.Name = "plugin/" + name
				plugins = append(plugins, name)
				opts.Packages = append(opts.Packages, p)
			}

		}
	}
	var e error
	if initial {
		e = c.Runtime.Initialize(ctx, opts)
	} else {
		e = c.Runtime.Reload(ctx, opts)
	}
	if e == nil {
		c.mu.Lock()
		c.tags = tags
		c.names = plugins
		c.mu.Unlock()
	}
	return e
}
func (c *Client) Mentions(ctx context.Context) (map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.tags), nil
}
func (c *Client) LocalSessions(ctx context.Context) ([]g.Info, error) {
	rows, e := c.Sessions(ctx)
	return slices.DeleteFunc(rows, func(i g.Info) bool { return i.CWD != c.Options.CWD }), e
}
func (c *Client) Get(ctx context.Context, id string) (g.Snapshot, error) {
	s, e := c.Session(ctx, id)
	if e == nil && s.Info.CWD != c.Options.CWD {
		return g.Snapshot{}, fmt.Errorf("different session cwd")
	}
	return s, e
}
func (c *Client) Select(ctx context.Context, o Options) error {
	i := g.Info{CWD: c.Options.CWD, Provider: o.Provider, Model: o.Model, Effort: o.Effort}
	if o.ID != "" {
		s, e := c.Get(ctx, o.ID)
		if e != nil {
			return e
		}
		i = s.Info
	} else if i.Provider == "" {
		rows, e := c.Sessions(ctx)
		if e != nil {
			return e
		}
		if len(rows) > 0 {
			prev := rows[0]
			for _, v := range rows {
				if v.CWD == i.CWD {
					prev = v
					break
				}
			}
			i.Provider = prev.Provider
			if i.Model == "" {
				i.Model = prev.Model
			}
			if i.Effort == "" {
				i.Effort = prev.Effort
			}
		} else {
			models, _, e := c.Models(ctx, "")
			if e != nil {
				return e
			}
			if len(models) > 0 {
				m := models[0].(map[string]any)
				i.Provider = m["provider"].(string)
				i.Model = m["id"].(string)
				i.Effort = "none"
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.info = i
	c.turn = nil
	return nil
}
func (c *Client) Info() g.Info { c.mu.Lock(); defer c.mu.Unlock(); return c.info }
func (c *Client) Change(ctx context.Context, s g.Settings) error {
	if s.Effort != "" && !slices.Contains([]string{"none", "low", "medium", "high", "xhigh", "max"}, s.Effort) {
		return fmt.Errorf("invalid effort")
	}
	i := c.Info()
	if i.ID != "" {
		if e := c.Update(ctx, i.ID, s); e != nil {
			return e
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
	c.mu.Lock()
	c.info = i
	c.mu.Unlock()
	return nil
}
func (c *Client) Prompt(ctx context.Context, in g.Input) (*g.Turn, error) {
	i := c.Info()
	o := g.TurnOptions{CWD: i.CWD, SessionID: i.ID, Input: in}
	if i.ID == "" {
		o.Model = i.Model
		o.Provider = i.Provider
		o.Effort = i.Effort
	}
	t, e := c.Turn(ctx, o)
	if e == nil {
		c.mu.Lock()
		c.turn = t
		c.info.ID = t.SessionID()
		c.mu.Unlock()
	}
	return t, e
}
func (c *Client) Current() *g.Turn { c.mu.Lock(); defer c.mu.Unlock(); return c.turn }
func (c *Client) Stop() {
	if t := c.Current(); t != nil {
		t.Stop()
	}
}
func (c *Client) Refresh(ctx context.Context) {
	id := c.Info().ID
	if id == "" {
		return
	}
	if s, e := c.Get(ctx, id); e == nil {
		c.mu.Lock()
		if id == c.info.ID {
			c.info = s.Info
		}
		c.mu.Unlock()
	}
}
