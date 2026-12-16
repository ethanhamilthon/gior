package tui

import (
	"context"
	"fmt"
	"github.com/ethanhamilthon/gior/giorclient/client"

	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
)

type note struct {
	name string
	n    int
}

// Built-in notes keep fixed slots so the status line does not reorder.
var builtinNotes = []string{"skill", "read", "view", "search", "bash"}

type progress struct {
	notes              []note // Built-ins first, then plugin names by first use.
	dropped, recovered int
	removed, added     int
}

// note returns a copy with name incremented; snapshots stay immutable.
func (p progress) note(name string) progress {
	notes := slices.Clone(p.notes)
	if i := slices.IndexFunc(notes, func(n note) bool { return n.name == name }); i >= 0 {
		notes[i].n++
	} else if j := slices.Index(builtinNotes, name); j >= 0 {
		at := len(notes)
		for i, n := range notes {
			if k := slices.Index(builtinNotes, n.name); k < 0 || k > j {
				at = i
				break
			}
		}
		notes = slices.Insert(notes, at, note{name, 1})
	} else {
		notes = append(notes, note{name, 1})
	}
	p.notes = notes
	return p
}

func (p progress) status(t tokens, prefix string, width int) string {
	if p.removed != 0 || p.added != 0 {
		diff := fmt.Sprintf("%s · %s-%d%s/%s+%d%s", t.subtle, t.negative, p.removed, t.muted, t.positive, p.added, reset)
		if ansi.StringWidth(prefix+diff) > width {
			return prefix
		}
		prefix += diff
	}
	sep := " · "
	counts := append(slices.Clone(p.notes), note{"", 0}, note{"drop", p.dropped}, note{"recover", p.recovered})
	for _, c := range counts {
		if c.name == "" {
			sep = " · "
		}
		if c.n == 0 {
			continue
		}
		part := fmt.Sprintf("%s%s%d %s%s", t.muted, sep, c.n, c.name, reset)
		if ansi.StringWidth(prefix+part) > width {
			break
		}
		prefix += part
		sep = ", "
	}
	return prefix
}

// Each file contributes one diff against its original contents for this turn.
type fileDiff struct {
	original       string
	removed, added int
}

// Tool calls and turn resets share mu. Frame ticks read immutable snapshots.
type tracker struct {
	mu      sync.Mutex
	latest  atomic.Pointer[progress]
	path    string
	pending fileDiff
	files   map[string]fileDiff
	images  []string // send_image payloads, in the order the turn will accept them.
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
	case "drop", "recover":
		if len(args) != 2 {
			return nil, fmt.Errorf("expected change count")
		}
		n, ok := args[1].(int)
		if !ok {
			return nil, fmt.Errorf("expected change count")
		}
		if args[0] == "drop" {
			p.dropped += n
		} else {
			p.recovered += n
		}
	case "note":
		name, ok := "", len(args) == 2
		if ok {
			name, ok = args[1].(string)
		}
		if !ok || name == "" {
			return nil, fmt.Errorf("expected note name")
		}
		p = p.note(name)
	case "reset":
		p = progress{}
		t.files = nil
		t.path, t.pending = "", fileDiff{}
		t.images = nil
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

		t.path, t.pending = "", fileDiff{}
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
			arg = filepath.Clean(arg)
			f, tracked := t.files[arg]
			if !tracked {
				before, ok := client.SnapshotFile(arg)
				if !ok {
					return nil, nil
				}
				f.original = before
			}
			t.path, t.pending = arg, f
		}
	case "finish":
		if len(args) > 1 && args[1] == true && t.path != "" {
			f := t.pending
			minus, plus := 0, 0
			if after, ok := client.SnapshotFile(t.path); ok {
				minus, plus = lineChanges(ctx, f.original, after)
			}
			p.removed += minus - f.removed
			p.added += plus - f.added
			f.removed, f.added = minus, plus
			if t.files == nil {
				t.files = make(map[string]fileDiff)
			}
			t.files[t.path] = f
		}
		t.path, t.pending = "", fileDiff{}
	default:
		return nil, fmt.Errorf("unknown info event")
	}
	t.latest.Store(&p)
	return nil, nil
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
