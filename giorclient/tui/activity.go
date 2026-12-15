package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

type progress struct {
	calls          string
	removed, added int
}

func (p progress) changes() string {
	if p.added == 0 && p.removed == 0 {
		return ""
	}
	return fmt.Sprintf("%s · +%d/-%d%s", muted, p.added, p.removed, reset)
}

// Tool calls and step resets share mu. Frame ticks read immutable snapshots.
type tracker struct {
	mu           sync.Mutex
	latest       atomic.Pointer[progress]
	order        []string
	counts       map[string]int
	path, before string
	images       []string // send_image payloads, in the order the turn will accept them.
}

func (t *tracker) countCall(name string) string {
	if name == "sh" {
		name = "bash"
	}
	if t.counts == nil {
		t.counts = make(map[string]int)
	}
	if t.counts[name] == 0 {
		t.order = append(t.order, name)
	}
	t.counts[name]++
	var s strings.Builder
	for i, op := range t.order {
		if i > 0 {
			s.WriteString(", ")
		}
		if n := t.counts[op]; n > 1 {
			fmt.Fprintf(&s, "%d ", n)
		}
		s.WriteString(op)
	}
	return s.String()
}

// takeImage returns the next image that send_image steered into the turn.
func (t *tracker) takeImage() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.images) == 0 {
		return ""
	}
	data := t.images[0]
	t.images = t.images[1:]
	return data
}

func (t *tracker) snapshot() progress {
	if t == nil {
		return progress{}
	}
	if p := t.latest.Load(); p != nil {
		return *p
	}
	return progress{}
}
func (t *tracker) info(ctx context.Context, args []any) (any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(args) == 0 {
		return nil, fmt.Errorf("expected info event")
	}
	p := t.snapshot()
	switch args[0] {
	case "reset":
		p = progress{}
		t.path, t.before = "", ""
		t.images = nil
		fallthrough
	case "step.finished":
		clear(t.counts)
		t.order = t.order[:0]
		p.calls = ""
	case "image":
		data, ok := "", len(args) == 2
		if ok {
			data, ok = args[1].(string)
		}
		if !ok {
			return nil, fmt.Errorf("expected image data")
		}
		t.images = append(t.images, data)
		return nil, nil
	case "start":
		if len(args) != 4 {
			return nil, fmt.Errorf("expected name, argument and cwd")
		}
		name, nok := args[1].(string)
		arg, aok := args[2].(string)
		cwd, cok := args[3].(string)
		if !nok || !aok || !cok {
			return nil, fmt.Errorf("expected strings for name, argument and cwd")
		}
		p.calls = t.countCall(name)
		t.latest.Store(&p)
		t.path, t.before = "", ""
		switch name {
		case "edit", "write", "append", "remove":
			if !filepath.IsAbs(arg) {
				arg = filepath.Join(cwd, arg)
			}
			if name == "remove" {
				fi, err := os.Lstat(arg)
				if err != nil || !fi.Mode().IsRegular() {
					return nil, nil
				}
			}
			if before, ok := snapshotFile(arg); ok {
				t.path, t.before = arg, before
			}
		}
		return nil, nil
	case "finish":
		if len(args) > 1 && args[1] == true && t.path != "" {
			if after, ok := snapshotFile(t.path); ok {
				minus, plus := lineChanges(ctx, t.before, after)
				p.removed += minus
				p.added += plus
			}
		}
		t.path, t.before = "", ""
	default:
		return nil, fmt.Errorf("unknown info event")
	}
	t.latest.Store(&p)
	return nil, nil
}

// Never read a device or an unbounded file for display statistics.
func snapshotFile(path string) (string, bool) {
	const limit = 4 << 20
	fi, err := os.Stat(path)
	if err != nil {
		return "", os.IsNotExist(err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return "", false
	}
	return string(b), true
}

// Myers distance needs only the current frontier to count inserted/deleted lines.
// Bound work for wholesale rewrites; never delay a turn for a pathological diff.
func lineChanges(ctx context.Context, before, after string) (int, int) {
	if before == after {
		return 0, 0
	}
	if strings.Count(before, "\n")+strings.Count(after, "\n") > 250000 {
		return 0, 0
	}
	lines := func(s string) []string {
		if s == "" {
			return nil
		}
		parts := strings.SplitAfter(s, "\n")
		if parts[len(parts)-1] == "" {
			parts = parts[:len(parts)-1]
		}
		return parts
	}
	a, b := lines(before), lines(after)
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return n, m
	}
	limit := min(n+m, 2048)
	v := make([]int, 2*limit+3)
	for d := 0; d <= limit && ctx.Err() == nil; d++ {
		for k := -d; k <= d; k += 2 {
			i := limit + 1 + k
			x := v[i+1]
			if k != -d && (k == d || v[i-1] >= x) {
				x = v[i-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[i] = x
			if x >= n && y >= m {
				return (d + n - m) / 2, (d + m - n) / 2
			}
		}
	}
	return n, m
}
