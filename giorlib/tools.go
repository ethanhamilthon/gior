package giorlib

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ethanhamilthon/gior/giorlib/internal/lua"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

const help = `Use the single lua tool to execute persistent Lua 5.4 code. Only print(...) and view(path) produce output. Functions:
read(path,startLine=1,limit) returns text. write(path,data) creates or overwrites. edit(path,old,new,count=1) requires exactly count literal matches (0=all).
sh(cmd,{cwd=...,timeout=120}) returns {out,err,code}. grep(pattern,{path='.',glob='*',limit=200,ignore_case=false}) returns matches (Go regexp). view(path) attaches an image. docs() returns this reference. docs("grep") and docs(name) give details.`

type tools struct {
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
		if len(a) == 3 && a[0] == "llm" {
			o := obj(a[2])
			text, _, err := Complete(ctx, str(a[1]), CompletionOptions{Home: home, Provider: str(o["provider"]), Model: str(o["model"]), Effort: str(o["effort"]), System: str(o["system"])})
			return text, err
		}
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
		if len(a) >= 2 {
			if (a[0] == "print" || a[0] == "writeout" || a[0] == "view") && ctx.Value(replOutput{}) == nil {
				return nil, errors.New("tool output outside REPL call")
			}
			switch a[0] {
			case "log", "read", "write", "print", "writeout", "sh", "grep", "view":
				return t.host(ctx, a)
			}
			if name, ok := a[1].(string); ok && a[0] == "client" && pkg[name] != nil {
				return pkg[name](ctx, a[2:])
			}
		}
		return nil, errors.New("invalid plugin binding")
	})
	t.repl = lua.New(t.host)
	plugins, err := ListPlugins(home)
	if err != nil {
		return err
	}
	names := []any{}
	for _, n := range plugins {
		names = append(names, n)
	}
	doc := help + "\nGlobal variables persist between calls; local variables do not. Helper paths and sh use this working directory: " + i.CWD
	v, err := t.plugins.Run(ctx, helperScript+"\n"+pluginScript, home, names, clientNames, source, doc)
	if err != nil {
		return err
	}
	cfg := v.(map[string]any)
	t.status = cfg["status"]
	doc = cfg["help"].(string)
	t.system = doc + "\n" + fmt.Sprint(cfg["system"])
	_, err = t.repl.Run(ctx, helperScript+"\n"+replScript, doc, cfg["names"], cfg["docs"])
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
	s := a[1].(string)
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
		b, err := os.ReadFile(path)
		return string(b), err
	case "write":
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(path, []byte(a[2].(string)), 0644)
	case "view":
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		mime := http.DetectContentType(b)
		if !strings.HasPrefix(mime, "image/") {
			return nil, errors.New("expected an image")
		}
		t.images = append(t.images, Image{mime, base64.StdEncoding.EncodeToString(b)})
	case "sh":
		return t.shell(ctx, s, a[2].(map[string]any))
	case "grep":
		return t.grep(ctx, s, a[2].(map[string]any))
	default:
		return nil, errors.New("unknown function")
	}
	return nil, nil
}
func (t *tools) shell(ctx context.Context, cmd string, opts map[string]any) (any, error) {
	sec, _ := opts["timeout"].(int64)
	if sec <= 0 {
		sec = 120
	}
	cwd, _ := opts["cwd"].(string)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(sec)*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
	c.Dir = t.path(cwd)
	var out, stderr bytes.Buffer
	c.Stdout = &out
	c.Stderr = &stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = time.Second
	err := c.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && c.ProcessState == nil {
		return nil, err
	}
	return map[string]any{"out": out.String(), "err": stderr.String(), "code": c.ProcessState.ExitCode()}, nil
}
func (t *tools) grep(ctx context.Context, pattern string, opts map[string]any) (any, error) {
	if opts["ignore_case"] == true {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	root, _ := opts["path"].(string)
	glob, _ := opts["glob"].(string)
	limit, _ := opts["limit"].(int64)
	if limit <= 0 {
		limit = 200
	}
	var b strings.Builder
	err = filepath.WalkDir(t.path(root), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if glob != "" {
			ok, err := filepath.Match(glob, d.Name())
			if !ok || err != nil {
				return err
			}
		}
		data, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			return err
		}
		name, _ := filepath.Rel(t.cwd, p)
		lines := strings.Split(string(data), "\n")
		margin, _ := opts["context"].(int64)
		radius := max(0, min(len(lines), int(margin)))
		next := 0
		for i, line := range lines {
			if i%128 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if re.MatchString(line) {
				for j := max(i-radius, next); j <= min(i+radius, len(lines)-1); j++ {
					fmt.Fprintf(&b, "%s:%d:%s\n", name, j+1, lines[j])
					next = j + 1
				}
				limit--
				if limit == 0 {
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	return b.String(), err
}
