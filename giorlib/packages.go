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
	"sync/atomic"
	"time"
	"unicode/utf8"
)

//go:embed plugins.lua
var bootstrap string

//go:embed repl.lua
var sandbox string

//go:embed scheduler.lua
var scheduler string

type CallContext struct {
	Context     context.Context
	Runtime     *Runtime
	Turn        *Turn
	Session     *Info
	Package     string
	synchronous bool
}

// Publish emits an application event during a synchronous tool invocation.
func (c CallContext) Publish(kind, text string) {
	if c.Turn == nil || c.Session == nil || !c.synchronous {
		return
	}
	ev := Event{Kind: kind, Text: text, SessionID: c.Session.ID, TurnID: c.Turn.turn}
	c.Turn.send(ev)
	c.Runtime.registry.notify(c.Turn, *c.Session, ev)
}

type Module map[string]func(CallContext, []any) (any, error)
type binding struct {
	p  *machine
	id any
}
type machine struct {
	name string
	*engine
	tail chan struct{}
	reg  *registry
}
type registry struct {
	rt                      *Runtime
	ctx                     context.Context
	cancel                  context.CancelFunc
	engine                  *engine
	commands                []Command
	machines                []*machine
	hooks                   map[string][]binding
	functions, instructions map[string]binding
	order                   []string

	mu     sync.Mutex
	closed bool
	// outputSize caps each Lua tool result in bytes; 0 means DefaultOutputSize.
	outputSize atomic.Int64
}

func (r *Runtime) report(e error) {
	if r.diagnostic != nil {
		r.diagnostic(e)
	}
}

type engine struct {
	vm *lua.VM
	mu sync.Mutex
}

func newEngine(src string) *engine {
	e := &engine{vm: lua.New()}
	if err := e.vm.Exec(context.Background(), scheduler+"\n"+src); err != nil {
		panic(err)
	}
	return e
}
func (r *Runtime) newRegistry() *registry {
	g := &registry{rt: r, engine: newEngine(bootstrap), hooks: map[string][]binding{}, functions: map[string]binding{}, instructions: map[string]binding{}}
	g.ctx, g.cancel = context.WithCancel(context.Background())
	return g
}
func (r *Runtime) Load(ctx context.Context, name string, modules map[string]string) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrClosed
	}
	if r.loading || len(r.active) > 0 || len(r.queue) > 0 {
		r.mu.Unlock()
		return ErrBusy
	}
	r.loading = true
	g := r.registry
	r.mu.Unlock()
	defer func() { r.mu.Lock(); r.loading = false; r.mu.Unlock() }()
	if name == "" {
		return errors.New("empty package name")
	}
	for _, m := range g.machines {
		if m.name == name {
			return fmt.Errorf("duplicate package %q", name)
		}
	}
	files := object{}
	for k, v := range modules {
		files[k] = v
	}
	var keys []any
	for k := range r.client {
		keys = append(keys, k)
	}
	p := &machine{name: name, engine: g.engine, reg: g, tail: make(chan struct{})}
	close(p.tail)
	result, err := (binding{p, 0}).invoke(CallContext{Context: ctx, Runtime: r}, []any{name, files, keys})
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err = p.vm.Exec(context.Background(), "commit()"); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.machines = append(g.machines, p)
	for _, x := range items(result["1"]) {
		a := obj(x)
		name := str(a["name"])
		id, _ := a["id"].(int64)
		b := binding{p, id}
		switch a["kind"] {
		case "command":
			cmd := Command{NS: str(a["ns"]), Name: name, Desc: str(a["desc"]), b: b}
			idx := slices.IndexFunc(g.commands, func(x Command) bool { return x.NS == cmd.NS && x.Name == cmd.Name })
			if idx < 0 {
				g.commands = append(g.commands, cmd)
			} else {
				g.commands[idx] = cmd
			}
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
		}
	}
	return nil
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
	// A raw coroutine.yield must not bypass the REPL allowlist.
	if (p.reg != nil) != (op == "api" || op == "module") {
		return object{"error": "invalid yield"}
	}
	name := str(args[0])
	a := args[1:]
	var err error
	switch op {
	case "call":
		out["values"], err = c.Runtime.registry.functions[name].invoke(c, a)
	case "module":
		out["value"], err = c.Runtime.client[name](c, a)
	case "json":
		var data []byte
		data, err = json.Marshal(a[0])
		out["value"] = string(data)
	case "print":
		line := fmt.Sprintln(a[0])
		c.Turn.state.out.WriteString(line)
		c.Turn.emit("tool.output.delta", line)
	case "context":
		err = c.Turn.changeContext(name, a)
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
		g.engine.vm.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
	g.cancel()
	<-done
}

type repl struct {
	system string
	limit  int
	count  int
	out    strings.Builder
	call   CallContext
	reset  bool
}

func (s *repl) prepare(t *Turn) error {
	g := t.rt.registry

	i := t.info
	s.call = CallContext{Context: t.ctx, Runtime: t.rt, Turn: t, Session: &i, synchronous: true}
	var parts []string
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
	s.system = strings.Join(parts, "\n\n")
	s.limit = g.outputLimit()
	var names []any
	for n := range g.functions {
		names = append(names, n)
	}
	v := t.rt.agent
	v.mu.Lock()
	defer v.mu.Unlock()
	_, err := v.vm.Run(t.ctx, "refresh(...)", t.id, names, s.reset)
	s.reset = err != nil
	return err
}
func (s *repl) execute(t *Turn, c Call) Record {
	s.out.Reset()
	var args struct{ Code string }
	e := json.Unmarshal([]byte(c.Arguments), &args)
	if e == nil {
		_, e = (binding{&machine{engine: t.rt.agent}, t.id}).invoke(s.call, []any{args.Code})
	}
	if e != nil {
		fmt.Fprintln(&s.out, "Lua error:", e)
	}
	return Record{Role: "tool", Text: clip(s.out.String(), s.limit), CallID: c.ID}
}
func (g *registry) outputLimit() int {
	if n := g.outputSize.Load(); n > 0 {
		return int(n)
	}
	return DefaultOutputSize
}

// clip keeps the head and tail of text within limit bytes and replaces the middle with a notice.
func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	notice := func(n int) string {
		return fmt.Sprintf("\n[truncated %d bytes from the middle; reread what you need from variables and keep each output under %s]\n", n, formatSize(limit))
	}
	keep := max(limit-len(notice(len(text))), 0)
	head := keep / 2
	tail := len(text) - (keep - head)
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	for tail < len(text) && !utf8.RuneStart(text[tail]) {
		tail++
	}
	return text[:head] + notice(tail-head) + text[tail:]
}
