package client

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"github.com/ethanhamilthon/gior/internal/jsonvalue"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type object = map[string]any

// Built-in helpers counted in client activity; plugins use client.note.
var helperNotes = map[string]string{"read": "read", "send_image": "view", "ls": "ls", "glob": "glob", "grep": "grep", "sh": "bash",
	"write": "write", "append": "write", "edit": "edit", "remove": "remove"}

type tools struct {
	cwd  string
	turn *g.Turn
	sent string // Base64 image that send_image delivered to the turn.
}

func common(o Options) g.Module {
	m := g.Module{"excluded": func(c g.CallContext, a []any) (any, error) {
		return slices.Contains(o.ExcludeBuiltins, a[0].(string)), nil
	}}
	for _, op := range strings.Fields("read write edit append remove ls glob grep sh send_image json_encode json_decode") {
		m[op] = func(c g.CallContext, a []any) (any, error) {
			t := tools{cwd: o.CWD, turn: c.Turn}
			if n := helperNotes[op]; n != "" {
				c.Publish("note", n)
			}
			var change FileChange
			track := false
			if c.Session != nil && (o.Track != nil || o.Mode == "acp" && c.Turn != nil) && len(a) > 0 {
				switch op {
				case "write", "append", "edit", "remove":
					if name, ok := a[0].(string); ok {
						change.Path = filepath.Clean(t.path(name))
						fi, err := os.Lstat(change.Path)
						change.Created = os.IsNotExist(err)
						change.Deleted = op == "remove"
						if change.Created || err == nil && fi.Mode().IsRegular() {
							change.Before, track = SnapshotFile(change.Path)
						}
					}
				}
			}
			v, e := t.host(c.Context, append([]any{op}, a...))
			if track && e == nil {
				if after, ok := SnapshotFile(change.Path); ok && (change.Before != after || change.Created || change.Deleted) {
					change.After = after
					if o.Track != nil {
						o.Track(c.Context, []any{"change", change})
						if err := saveChange(o.Home, c.Session.ID, change); err != nil {
							c.Publish("warning", "Cannot save session diff: "+err.Error())
						}
					}
					if o.Mode == "acp" && change.Before != after {
						data, _ := json.Marshal(map[string]string{"path": change.Path, "oldText": change.Before, "newText": after})
						c.Publish("file.changed", string(data))
					}
				}
			}
			if o.Track != nil && e == nil && t.sent != "" {
				o.Track(c.Context, []any{"image", t.sent})
			}
			return v, e
		}
	}
	return m
}
func (t *tools) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(t.cwd, p)
}
func (t *tools) host(ctx context.Context, a []any) (any, error) {
	op := a[0].(string)
	if op == "ls" && len(a) == 1 {
		a = append(a, ".")
	}
	if op == "json_encode" {
		data, err := json.Marshal(a[1])
		return string(data), err
	}
	s, ok := a[1].(string)
	if !ok {
		return nil, fmt.Errorf("%s expects a string", op)
	}
	if op == "json_decode" {
		return jsonvalue.Decode(s)
	}
	path := t.path(s)
	switch op {
	case "edit":
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		old, repl := a[2].(string), a[3].(string)
		n := 1
		if len(a) > 4 {
			n = int(a[4].(int64))
		}
		if old == "" || n != 0 && strings.Count(string(b), old) != n {
			return nil, errors.New("unexpected match count")
		}
		return nil, writeAtomic(path, strings.ReplaceAll(string(b), old, repl))
	case "read":
		if len(a) == 3 {
			a = append(a, int64(-1))
		}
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
	case "send_image":
		if t.turn == nil {
			return nil, g.ErrClosed
		}
		f, e := os.Open(path)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, 2<<20+1))
		if e != nil {
			return nil, e
		}
		data := base64.StdEncoding.EncodeToString(b)
		if _, e = t.turn.Steer(g.Input{Images: []string{data}}); e != nil {
			return nil, e
		}
		t.sent = data
		return nil, nil
	case "sh", "grep":
		var opts object
		if len(a) > 2 {
			opts, _ = a[2].(object)
		}
		if op == "sh" {
			return t.shell(ctx, s, opts)
		}
		return t.grep(ctx, s, opts)
	default:
		return nil, errors.New("unknown function")
	}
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
	if input, ok := opts["stdin"].(string); ok {
		c.Stdin = strings.NewReader(input)
	}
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
