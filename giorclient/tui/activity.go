package tui

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
)

type note struct {
	name string
	n    int
}

// Built-in notes keep fixed slots so the status line does not reorder.
var builtinNotes = []string{"skill", "read", "view", "search", "bash", "spawn"}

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
	mu     sync.Mutex
	latest atomic.Pointer[progress]
	files  map[string]fileDiff
	images []string // send_image payloads, in the order the turn will accept them.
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
	case "change":
		change := args[1].(client.FileChange)
		f, tracked := t.files[change.Path]
		if !tracked {
			f.original = change.Before
		}
		minus, plus, _ := client.LineChanges(ctx, f.original, change.After)
		p.removed += minus - f.removed
		p.added += plus - f.added
		f.removed, f.added = minus, plus
		if t.files == nil {
			t.files = make(map[string]fileDiff)
		}
		t.files[change.Path] = f
	default:
		return nil, fmt.Errorf("unknown info event")
	}
	t.latest.Store(&p)
	return nil, nil
}
