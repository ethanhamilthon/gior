package giorlib

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ethanhamilthon/gior/giorlib/internal/lua"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed helpers.lua
var helperScript string

//go:embed plugins.lua
var pluginScript string

//go:embed repl.lua
var replScript string

//go:embed self.lua
var selfScript string

const help = `Work in persistent Lua 5.4 using the single lua tool. Only print(...) and view(path) produce output. Batch independent operations and reuse globals.
Prefer native helpers over shell commands for inspection and authorized changes. Filter and combine results in Lua. Use sh for Git, builds, tests, external programs or unsupported operations.
ls(path='.') and glob('**/*.go') return entry and file arrays respectively. read(path,startLine=1,limit) returns text.
grep(pattern,{path='.',glob='*',limit=200,ignore_case=false,context=0,before=n,after=n,files_only=false}) uses Go regexp; path/glob accept lists. Returns path:line:text or a file list. Example: print(ls('specs')); print(grep('func Start',{glob='*.go',context=2}))
write(path,data) overwrites. append(path,data) appends. remove(path) deletes one file or empty directory. edit(path,old,new,count=1) requires exactly count literal matches (0=all).
encode_json(value) and decode_json(text) convert JSON (null = decode_json("null")). sh(cmd,{cwd=...,timeout=120}) returns {out,err,code}, plus truncated=true beyond 4 MiB per stream or timeout=true on timeout (partial output, code 124). view(path) attaches an image (max 2 MiB, 2800 px per side). docs() returns this reference; docs(name) gives details.`

type tools struct {
	exclude   []string
	noPlugins bool
	dispatcher
	session           func() any
	resumed           bool
	update            func(context.Context, Settings, string) error
	plugins, repl     *lua.VM
	home, cwd, system string
	out               strings.Builder
	images            []Image
}

func (t *tools) close() { t.repl.Close(); t.plugins.Close() }
func infoTable(i Info, busy bool) map[string]any {
	return map[string]any{"id": i.ID, "title": i.Title, "cwd": i.CWD, "provider": i.Provider, "model": i.Model, "effort": i.Effort, "busy": busy}
}
func (t *tools) init(ctx context.Context, home string, i Info, source string, pkg LuaPackage) error {
	t.vm = make(chan struct{}, 1)
	t.home = home
	t.cwd = i.CWD
	pkg = maps.Clone(pkg)
	clientNames := make([]any, 0, len(pkg))
	for name, fn := range pkg {
		if fn == nil {
			return fmt.Errorf("nil client function %q", name)
		}
		clientNames = append(clientNames, name)
	}
	t.plugins = lua.New(func(ctx context.Context, a []any) (any, error) {
		if len(a) == 1 && a[0] == "session" {
			if t.session == nil {
				return infoTable(i, false), nil
			}
			return t.session(), nil
		}
		if len(a) == 2 && a[0] == "update" {
			if t.update == nil {
				return nil, errors.New("no active session")
			}
			m := obj(a[1])
			return nil, t.update(ctx, Settings{Provider: str(m["provider"]), Model: str(m["model"]), Title: str(m["title"]), Effort: str(m["effort"])}, str(m["if_title"]))
		}
		if len(a) == 1 && a[0] == "providers" {
			ps, err := ListProviders(ctx, home)
			if err != nil {
				return nil, err
			}
			out := make([]any, len(ps))
			for i, p := range ps {
				out[i] = object{"name": p.Name, "protocol": p.Protocol, "url": p.URL}
			}
			return out, nil
		}
		if len(a) == 3 && a[0] == "llm" {
			o := obj(a[2])
			text, _, err := Complete(ctx, str(a[1]), CompletionOptions{Home: home, Provider: str(o["provider"]), Model: str(o["model"]), Effort: str(o["effort"]), System: str(o["system"])})
			return text, err
		}
		if len(a) >= 2 {
			if (a[0] == "print" || a[0] == "writeout" || a[0] == "view") && ctx.Value(replOutput{}) == nil {
				return nil, errors.New("tool output outside REPL call")
			}
			switch a[0] {
			case "log", "read", "write", "print", "writeout", "sh", "grep", "view", "ls", "glob", "append", "remove", "json", "decode_json":
				return t.host(ctx, a)
			}
			if name, ok := a[1].(string); ok && a[0] == "client" && pkg[name] != nil {
				return pkg[name](ctx, a[2:])
			}
		}
		return nil, errors.New("invalid plugin binding")
	})
	t.repl = lua.New(t.host)
	var plugins []string
	if !t.noPlugins {
		var err error
		plugins, err = ListPlugins(home)
		if err != nil {
			return err
		}
	}
	names := []any{}
	for _, n := range plugins {
		names = append(names, n)
	}
	excluded := make([]any, 0, len(t.exclude))
	for _, name := range t.exclude {
		excluded = append(excluded, name)
	}
	doc := help
	if len(excluded) > 0 {
		doc = "Work in persistent Lua 5.4. Available helpers are listed below."
	}
	doc += "\nThe agent REPL has no os, io, package, debug or file/module loaders. Use available helpers for system operations."
	doc += "\nGlobal variables persist between calls; local variables do not. Helper paths and sh use this working directory: " + i.CWD
	v, err := t.plugins.Run(ctx, helperScript+"\n"+pluginScript, home, names, clientNames, source, doc, selfScript, t.noPlugins)
	if err != nil {
		return err
	}
	cfg := v.(map[string]any)
	t.status = cfg["status"]
	doc = cfg["help"].(string)
	t.system = doc + "\n" + fmt.Sprint(cfg["system"])
	v, err = t.repl.Run(ctx, helperScript+"\n"+replScript, doc, cfg["names"], cfg["docs"], excluded)
	if err == nil && len(excluded) > 0 {
		t.system += "\nAvailable helpers: " + str(v)
	}
	return err
}

type replOutput struct{}

func (t *tools) log(text string) {
	f, err := os.OpenFile(filepath.Join(t.home, "gior.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		defer f.Close()
		fmt.Fprintln(f, time.Now().Format(time.RFC3339), text)
	}
}
func (t *tools) execute(ctx context.Context, c Call) Record {
	t.out.Reset()
	t.images = nil
	var args struct{ Code string }
	err := json.Unmarshal([]byte(c.Arguments), &args)
	if err == nil {
		err = t.repl.Exec(ctx, args.Code)
	}
	if err != nil {
		fmt.Fprintln(&t.out, "Lua error:", err)
	}
	return Record{Role: "tool", CallID: c.ID, Text: t.out.String(), Images: t.images}
}
func (t *tools) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(t.cwd, p)
}
func (t *tools) host(ctx context.Context, a []any) (any, error) {
	op := a[0].(string)
	if op == "json" {
		data, err := json.Marshal(a[1])
		return string(data), err
	}
	s, ok := a[1].(string)
	if !ok {
		return nil, fmt.Errorf("%s expects a string", op)
	}
	if op == "decode_json" {
		return decodeJSON(s)
	}
	path := t.path(s)
	switch op {
	case "log":
		t.log(s)
	case "plugin":
		return t.call(context.WithValue(ctx, replOutput{}, true), "return invoke(...)", a[1:]...)
	case "print":
		fmt.Fprintln(&t.out, s)
	case "writeout":
		t.out.WriteString(s)
	case "read":
		if len(a) == 4 {
			start, limit := a[2].(int64), a[3].(int64)
			var b strings.Builder
			err := scanLines(ctx, path, func(i int64, line string) bool {
				if limit == 0 {
					return false
				}
				if i >= start {
					if i > max(1, start) {
						b.WriteByte('\n')
					}
					b.WriteString(line)
					limit--
				}
				return limit != 0
			})
			return b.String(), err
		}
		b, err := os.ReadFile(path)
		return string(b), err
	case "ls":
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		names := make([]any, 0, len(entries))
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		return names, nil
	case "glob":
		return t.glob(ctx, s)
	case "remove":
		if s == "" {
			return nil, errors.New("empty path")
		}
		return nil, os.Remove(path)
	case "write", "append":
		data, ok := a[2].(string)
		if !ok {
			return nil, fmt.Errorf("%s expects string data", op)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, err
		}
		if op == "write" {
			return nil, writeAtomic(path, data)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return nil, err
		}
		_, err = f.WriteString(data)
		return nil, errors.Join(err, f.Close())
	case "view":
		img, err := viewImage(path)
		if err != nil {
			return nil, err
		}
		t.images = append(t.images, img)
	case "sh":
		return t.shell(ctx, s, a[2].(map[string]any))
	case "grep":
		return t.grep(ctx, s, a[2].(map[string]any))
	default:
		return nil, errors.New("unknown function")
	}
	return nil, nil
}

type shellOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (o *shellOutput) Write(p []byte) (int, error) {
	n := min(len(p), 4<<20-o.buf.Len())
	o.buf.Write(p[:n])
	o.truncated = o.truncated || n < len(p)
	return len(p), nil
}

func (t *tools) shell(ctx context.Context, cmd string, opts map[string]any) (any, error) {
	sec, _ := opts["timeout"].(int64)
	if sec <= 0 {
		sec = 120
	}
	cwd, _ := opts["cwd"].(string)
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, time.Duration(sec)*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
	c.Dir = t.path(cwd)
	var out, stderr shellOutput
	c.Stdout = &out
	c.Stderr = &stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = time.Second
	err := c.Run()
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	if err != nil && c.ProcessState == nil {
		return nil, err
	}
	result := object{"out": out.buf.String(), "err": stderr.buf.String(), "code": c.ProcessState.ExitCode()}
	if ctx.Err() == context.DeadlineExceeded {
		result["timeout"] = true
		result["code"] = 124
	}
	if out.truncated || stderr.truncated {
		result["truncated"] = true
	}
	return result, nil
}
func writeAtomic(path, data string) error {
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info != nil {
		if info.Mode()&os.ModeSymlink != 0 {
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			info, err = os.Stat(path)
			if err != nil {
				return err
			}
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", path)
		}
	}
	tmp := filepath.Join(filepath.Dir(path), ".gior-"+rand.Text())
	mode := os.FileMode(0644)
	if info != nil {
		mode = info.Mode().Perm()
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	_, err = f.WriteString(data)
	if err == nil && info != nil {
		err = f.Chmod(mode)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
