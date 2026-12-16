package client

import (
	"context"
	"embed"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

//go:embed init.lua commands/*.lua skills/*.lua
var startup embed.FS

type Options struct {
	Home, CWD, ID, Provider, Model, Effort, Mode string
	NoPlugins                                    bool
	ExcludeBuiltins                              []string
	Track                                        func(context.Context, []any) (any, error) `json:"-"`
	NativeHelp                                   string                                    `json:"-"`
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
	trust      any
	defaults   g.Info
	skills     map[string]skill
	metadata   map[[2]string]ModelInfo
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
func modules(dir fs.FS) (map[string]string, error) {
	out := map[string]string{}
	err := fs.WalkDir(dir, ".", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".lua") {
			return nil
		}
		b, err := fs.ReadFile(dir, path)
		if err != nil {
			return err
		}
		k := strings.ReplaceAll(strings.TrimSuffix(strings.TrimSuffix(path, ".lua"), "/init"), "/", ".")
		if _, ok := out[k]; ok {
			return fmt.Errorf("duplicate module %q", k)
		}
		out[k] = string(b)
		return nil
	})
	return out, err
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
	c := &Client{Options: o}
	mod := common(o)
	if o.Mode == "tui" {
		mod["session_changes"] = sessionChanges(o.Home)
	}
	c.skillModule(mod)
	mod["set_model_info"] = func(cc g.CallContext, args []any) (any, error) {
		if cc.Package != "__builtin-model-info" {
			return nil, fmt.Errorf("reserved callback")
		}
		models := map[[2]string]ModelInfo{}
		rows, _ := args[0].([]any)
		for _, row := range rows {
			m := row.(map[string]any)
			provider := m["provider"].(string)
			id := m["id"].(string)
			size, _ := m["context"].(float64)
			priced, _ := m["priced"].(bool)
			models[[2]string{provider, id}] = ModelInfo{Context: int(size), Priced: priced}
		}
		c.mu.Lock()
		c.metadata = models
		c.mu.Unlock()
		return nil, nil
	}
	for k, v := range o.Module {
		mod[k] = v
	}
	mod["pin"] = func(cc g.CallContext, args []any) (any, error) {
		if len(args) != 2 || (args[0] != "md" && args[0] != "diff") {
			return nil, fmt.Errorf("pin expects ('md' or 'diff', text)")
		}
		if _, ok := args[1].(string); !ok {
			return nil, fmt.Errorf("pin expects string text")
		}
		if pin := o.Module["pin"]; pin != nil {
			return pin(cc, args)
		}
		return nil, nil
	}
	mod["set_trust"] = func(cc g.CallContext, a []any) (any, error) {
		if cc.Package != "__builtin-tui" {
			return nil, fmt.Errorf("reserved callback")
		}
		c.trust = a[0]
		return nil, nil
	}
	mod["defaults"] = func(cc g.CallContext, a []any) (any, error) {
		if cc.Package != "__builtin-client" {
			return nil, fmt.Errorf("reserved callback")
		}
		c.defaults.Provider, _ = a[0].(string)
		c.defaults.Model, _ = a[1].(string)
		return nil, nil
	}
	r, e := g.Open(g.Options{Client: mod, Database: filepath.Join(o.Home, "main.db"), Diagnostic: func(e error) { fmt.Fprintln(os.Stderr, e) }})
	if e != nil {
		return nil, e
	}
	c.Runtime = r
	if e = c.load(ctx, nil); e != nil {
		r.Close()
		return nil, e
	}
	return c, nil
}
func (c *Client) Trust(ctx context.Context, yes bool) error {
	if e := c.Unload(); e != nil {
		return e
	}
	return c.load(ctx, &yes)
}
func (c *Client) Reload(ctx context.Context) error {
	if e := c.Unload(); e != nil {
		return e
	}
	return c.load(ctx, nil)
}
func (c *Client) Plugins() []string { return slices.Clone(c.names) }
func (c *Client) load(ctx context.Context, decision *bool) error {
	o := c.Options
	c.names = nil
	c.NeedsTrust = false
	builtin, e := modules(startup)
	if e != nil {
		return e
	}
	c.skills = make(map[string]skill)
	if e = c.Load(ctx, "__builtin-client", builtin); e != nil {
		return e
	}
	source := o.Source
	mode := map[string]string{"skills.tui": builtin["skills.tui"]}
	source += fmt.Sprintf("\nrequire('skills.tui')(%q)\n", o.NativeHelp)
	if o.Mode == "tui" {
		source += fmt.Sprintf("\nlocal data=require('gior').data;local k=%q\n", "trust:"+o.CWD)
		if decision != nil {
			source += fmt.Sprintf("data.update(k,%t)\n", *decision)
		}
		source += "require('client').set_trust(data.get(k))"
	}
	mode["init"] = source
	if e = c.Load(ctx, "__builtin-"+o.Mode, mode); e != nil {
		return e
	}
	if !o.NoPlugins {
		if err := c.loadPlugins(ctx); err != nil {
			return err
		}
	}
	if o.Mode == "tui" || o.Mode == "acp" {
		if err := c.Load(ctx, "__builtin-model-info", map[string]string{"init": builtin["commands.metadata"]}); err != nil {
			return err
		}
	}
	if o.Mode == "tui" && o.Module["set_tokens"] != nil {
		return c.Load(ctx, "__builtin-accent", map[string]string{"init": builtin["commands.accent"]})
	}
	return nil
}
func (c *Client) loadPlugins(ctx context.Context) error {
	o := c.Options
	global, local := filepath.Join(o.Home, "plugins"), filepath.Join(o.CWD, ".gior", "plugins")
	for idx, root := range []string{global, local} {
		if idx == 1 && global == local {
			continue
		}
		ns, e := names(root)
		if e != nil {
			return e
		}
		prefix := "plugin-"
		if idx == 1 {
			prefix = "local-"
			c.Local = ns
			if o.Mode == "tui" && c.trust != true {
				c.NeedsTrust = len(ns) > 0 && c.trust == nil
				continue
			}
		}
		for _, name := range ns {
			files, err := modules(os.DirFS(filepath.Join(root, name)))
			if err == nil {
				err = c.Load(ctx, prefix+name, files)
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				fmt.Fprintln(os.Stderr, err)
				continue
			}
			c.names = append(c.names, prefix+name)
		}
	}
	return nil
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
			i.Provider = c.defaults.Provider
			if i.Model == "" {
				i.Model = c.defaults.Model
			}
			if i.Effort == "" {
				i.Effort = "none"
			}
		}
	}
	if i.ID == "" {
		id := c.Draft(i)
		draft, err := c.Session(ctx, id)
		if err != nil {
			return err
		}
		i = draft.Info
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.info = i
	c.turn = nil
	return nil
}
func (c *Client) Info() g.Info { c.mu.Lock(); defer c.mu.Unlock(); return c.info }
func (c *Client) Prompt(ctx context.Context, in g.Input) (*g.Turn, error) {
	i := c.Info()
	o := g.TurnOptions{SessionID: i.ID, Input: in}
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

// ModelInfo contains only explicit settings, independent of discovery caches.
type ModelInfo struct {
	Context int
	Priced  bool
}

func (c *Client) ModelInfo(i g.Info) ModelInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.metadata[[2]string{i.Provider, i.Model}]
}
