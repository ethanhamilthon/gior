package giorlib

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ethanhamilthon/gior/giorlib/internal/lua"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed plugins.lua
var bootstrap string

//go:embed repl.lua
var sandbox string

type Package struct {
	Name  string
	Files map[string][]byte
}
type CallContext struct {
	depth   int
	Context context.Context
	Runtime *Runtime
	Turn    *Turn
	Session *Info
	Package string
}
type Module map[string]func(CallContext, []any) (any, error)
type binding struct {
	p  *machine
	id int64
}
type machine struct {
	name string
	vm   *lua.VM
	mu   sync.Mutex
	tail chan struct{}
	reg  *registry
}
type registry struct {
	rt                      *Runtime
	ctx                     context.Context
	cancel                  context.CancelFunc
	modules                 map[string]Module
	machines                []*machine
	hooks                   map[string][]binding
	functions, instructions map[string]binding
	order                   []string
	skills                  map[string]object
	mu                      sync.Mutex
	closed                  bool
}

func (r *Runtime) report(e error) {
	if r.diagnostic != nil {
		r.diagnostic(e)
	}
}
func (r *Runtime) build(ctx context.Context, o ReloadOptions, strict bool) (*registry, error) {
	g := &registry{rt: r, modules: o.Modules, hooks: map[string][]binding{}, functions: map[string]binding{}, instructions: map[string]binding{}, skills: map[string]object{}}
	g.ctx, g.cancel = context.WithCancel(context.Background())
	mods := object{}
	for key, m := range o.Modules {
		var keys []any
		for name := range m {
			keys = append(keys, name)
		}
		mods[key] = keys
	}
	seen := map[string]bool{}
	for _, pkg := range o.Packages {
		if seen[pkg.Name] {
			g.dispose()
			return nil, fmt.Errorf("duplicate package %q", pkg.Name)
		}
		seen[pkg.Name] = true
		p := &machine{name: pkg.Name, vm: lua.New(nil), reg: g, tail: make(chan struct{})}
		close(p.tail)
		files := object{}
		for k, v := range pkg.Files {
			files[k] = string(v)
		}
		_, e := p.vm.Run(ctx, bootstrap, files, mods)
		var result object
		if e == nil {
			result, e = (binding{p, 0}).invoke(CallContext{Context: ctx, Runtime: r}, nil)
		}
		if e != nil {
			p.vm.Close()
			e = fmt.Errorf("%s: %w", pkg.Name, e)
			if strict || ctx.Err() != nil {
				g.dispose()
				return nil, e
			}
			r.report(e)
			continue
		}
		g.machines = append(g.machines, p)
		for _, x := range items(result["1"]) {
			a := obj(x)
			name := str(a["name"])
			id, _ := a["id"].(int64)
			b := binding{p, id}
			switch a["kind"] {
			case "on":
				g.hooks[name] = append(g.hooks[name], b)
			case "fn":
				g.functions[name] = b
			case "instruction":
				if !slices.Contains(g.order, name) {
					g.order = append(g.order, name)
				}
				g.instructions[name] = b
			case "remove":
				delete(g.instructions, name)
			case "skill":
				g.skills[name] = a
			}
		}
	}
	return g, nil
}
func pack(a []any) object {
	m := object{"n": len(a)}
	for i, v := range a {
		m[strconv.Itoa(i+1)] = v
	}
	return m
}
func unpack(m object) []any {
	n, _ := m["n"].(int64)
	if n < 0 || n > 10000 {
		return nil
	}
	a := make([]any, n)
	for i := range a {
		a[i] = m[strconv.Itoa(i+1)]
	}
	return a
}

// Only resume under the VM lock. Go operations and nested calls run outside it.
func (b binding) invoke(c CallContext, args []any) (object, error) {
	p := b.p
	if p == nil {
		return nil, errors.New("unknown function")
	}
	if c.depth >= 64 {
		return nil, errors.New("package call depth exceeded")
	}
	c.depth++
	c.Package = p.name
	key := newID()
	var id any = b.id
	input := pack(args)
	for {
		p.mu.Lock()
		res, e := p.vm.Run(c.Context, "return schedule(...)", key, id, input)
		if e != nil {
			p.vm.Run(context.Background(), "return schedule(...)", key, -1, nil)
		}
		p.mu.Unlock()
		if e != nil {
			return nil, e
		}
		m := obj(res)
		if done := obj(m["done"]); done != nil {
			return done, nil
		}
		id = nil
		input = p.service(c, str(m["op"]), unpack(obj(m["args"])))
	}
}
func (p *machine) service(c CallContext, op string, args []any) (out object) {
	out = object{}
	defer func() {
		if x := recover(); x != nil {
			out["error"] = fmt.Sprint(x)
		}
	}()
	name := str(args[0])
	a := args[1:]
	var err error
	switch op {
	case "call":
		out["values"], err = p.reg.functions[name].invoke(c, a)
	case "module":
		mod, k, _ := strings.Cut(name, ".")
		out["value"], err = p.reg.modules[mod][k](c, a)
	case "api":
		out["values"], err = api(c, name, a)
	default:
		err = errors.New("invalid yield")
	}
	if err != nil {
		out["error"] = err.Error()
	}
	return
}
func (g *registry) notify(t *Turn, i Info, e Event) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	for _, b := range g.hooks[e.Kind] {
		p := b.p
		prev := p.tail
		done := make(chan struct{})
		p.tail = done
		go func() {
			defer close(done)
			// Even on shutdown the tail must not finish before its predecessors:
			// disposal uses it as a barrier before closing the native VM.
			<-prev
			if g.ctx.Err() != nil {
				return
			}
			c := CallContext{Context: g.ctx, Runtime: g.rt, Turn: t}
			if i.ID != "" {
				snapshot := i
				snapshot.Active = t != nil && e.Kind != "turn.finished" && e.Kind != "turn.error" && e.Kind != "turn.cancelled"
				c.Session = &snapshot
			}
			eventSession := infoTable(i)
			if c.Session != nil {
				eventSession = infoTable(*c.Session)
			}
			_, err := b.invoke(c, []any{object{"kind": e.Kind, "text": e.Text, "session": eventSession, "session_id": i.ID, "turn_id": e.TurnID}})
			if err != nil {
				g.rt.report(fmt.Errorf("%s/%s: %w", p.name, e.Kind, err))
			}
		}()
	}
}
func (g *registry) close() {
	g.notify(nil, Info{}, Event{Kind: "app.quit"})
	g.dispose()
}
func (g *registry) dispose() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	done := make(chan struct{})
	go func() {
		for _, p := range g.machines {
			<-p.tail
		}
		for _, p := range g.machines {
			p.vm.Close()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
	g.cancel()
}

type repl struct {
	vm     *lua.VM
	system string
	count  int
	out    strings.Builder
	call   CallContext
	reg    *registry
}

func newRepl() *repl {
	s := &repl{}
	s.vm = lua.New(func(ctx context.Context, a []any) (any, error) {
		switch a[0] {
		case "call":
			return s.reg.functions[str(a[1])].invoke(s.call, a[2:])
		case "json":
			v, e := json.Marshal(a[1])
			return string(v), e
		case "print":
			line := fmt.Sprintln(a[1])
			s.out.WriteString(line)
			s.call.Turn.emit("tool.output.delta", line)
		case "skill":
			if v := s.reg.skills[str(a[1])]; v != nil {
				s.call.Turn.emit("skill.read", str(a[1]))
				return v["body"], nil
			}
			return nil, errors.New("unknown skill")
		}
		return nil, nil
	})
	if e := s.vm.Exec(context.Background(), sandbox); e != nil {
		panic(e)
	}
	return s
}
func (s *repl) prepare(t *Turn) error {
	g := t.rt.registry
	s.reg = g
	i := t.info
	s.call = CallContext{Context: t.ctx, Runtime: t.rt, Turn: t, Session: &i}
	var parts, skills []string
	for _, k := range g.order {
		if b, ok := g.instructions[k]; ok {
			v, e := b.invoke(s.call, nil)
			if e != nil {
				return e
			}
			if text := str(v["1"]); text != "" {
				parts = append(parts, text)
			}
		}
	}
	for k, v := range g.skills {
		skills = append(skills, k+": "+str(v["desc"]))
	}
	slices.Sort(skills)
	if len(skills) > 0 {
		parts = append(parts, "Available skills:\n"+strings.Join(skills, "\n"))
	}
	s.system = strings.Join(parts, "\n\n")
	var names []any
	for n := range g.functions {
		names = append(names, n)
	}
	_, err := s.vm.Run(t.ctx, "_refresh(...)", names)
	return err
}
func (s *repl) execute(t *Turn, c Call) Record {
	s.out.Reset()
	var args struct{ Code string }
	e := json.Unmarshal([]byte(c.Arguments), &args)
	if e == nil {
		e = s.vm.Exec(t.ctx, args.Code)
	}
	if e != nil {
		fmt.Fprintln(&s.out, "Lua error:", e)
	}
	return Record{Role: "tool", Text: s.out.String(), CallID: c.ID}
}
