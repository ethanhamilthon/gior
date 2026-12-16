package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ethanhamilthon/gior/giorclient/client"
)

type note struct {
	name string
	n    int
}

// Built-in notes keep fixed slots so step rows do not reorder; plugin notes follow.
var builtinNotes = []string{"read", "grep", "glob", "ls", "view", "write", "edit", "remove", "bash", "spawn", "skill"}

// tally counts tool notes and file changes for a turn or for one step.
type tally struct {
	notes          []note // Built-ins first, then plugin names by first use.
	files          int    // Files whose diff is not empty.
	removed, added int
}

type progress struct {
	turn, step tally
}

// addNote returns a copy with name incremented; snapshots stay immutable.
func addNote(notes []note, name string) []note {
	notes = slices.Clone(notes)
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
	return notes
}

func (c tally) tools() int {
	n := 0
	for _, x := range c.notes {
		n += x.n
	}
	return n
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// diff renders the file block, or "" when nothing changed.
func (c tally) diff(t tokens) string {
	if c.files == 0 {
		return ""
	}
	return fmt.Sprintf("%s%s %s−%d%s/%s+%d%s", t.muted, plural(c.files, "file"), t.negative, c.removed, t.muted, t.positive, c.added, reset)
}

// parts renders file changes, built-in tools and plugin notes as separate blocks.
func (c tally) parts(t tokens) []string {
	var out []string
	if d := c.diff(t); d != "" {
		out = append(out, d)
	}
	var builtin, plugin []string
	for _, n := range c.notes {
		s := fmt.Sprintf("%d %s", n.n, n.name)
		if slices.Contains(builtinNotes, n.name) {
			builtin = append(builtin, s)
		} else {
			plugin = append(plugin, s)
		}
	}
	for _, group := range [][]string{builtin, plugin} {
		if len(group) > 0 {
			out = append(out, t.muted+strings.Join(group, ", ")+reset)
		}
	}
	return out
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
	files  map[string]fileDiff // Diffs against the turn start.
	steps  map[string]fileDiff // Diffs against the step start.
	images []string            // send_image payloads, in the order the turn will accept them.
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
	case "note":
		name, ok := "", len(args) == 2
		if ok {
			name, ok = args[1].(string)
		}
		if !ok || name == "" {
			return nil, fmt.Errorf("expected note name")
		}
		p.turn.notes = addNote(p.turn.notes, name)
		p.step.notes = addNote(p.step.notes, name)
	case "reset":
		p = progress{}
		t.files, t.steps = nil, nil
		t.images = nil
	case "step":
		p.step = tally{}
		t.steps = nil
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
		if t.files == nil {
			t.files = make(map[string]fileDiff)
		}
		if t.steps == nil {
			t.steps = make(map[string]fileDiff)
		}
		p.turn = track(ctx, p.turn, t.files, change)
		p.step = track(ctx, p.step, t.steps, change)
	default:
		return nil, fmt.Errorf("unknown info event")
	}
	t.latest.Store(&p)
	return nil, nil
}

// track folds one change into c, diffing against the first contents seen in files.
func track(ctx context.Context, c tally, files map[string]fileDiff, change client.FileChange) tally {
	f, tracked := files[change.Path]
	if !tracked {
		f.original = change.Before
	}
	minus, plus, _ := client.LineChanges(ctx, f.original, change.After)
	if f.removed+f.added == 0 && minus+plus > 0 {
		c.files++
	} else if f.removed+f.added > 0 && minus+plus == 0 {
		c.files--
	}
	c.removed += minus - f.removed
	c.added += plus - f.added
	f.removed, f.added = minus, plus
	files[change.Path] = f
	return c
}
