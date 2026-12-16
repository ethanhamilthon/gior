package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	g "github.com/ethanhamilthon/gior/giorlib"
)

// Keep the first preimage and the last successful tool result, not the
// current working tree: another session may have changed the same file.
type FileChange struct {
	Path, Before, After string
	Created, Deleted    bool
}

func changeDir(home, id string) string {
	return filepath.Join(home, "diffs", fmt.Sprintf("%x", sha256.Sum256([]byte(id))))
}

func loadChange(path string) (FileChange, error) {
	var f FileChange
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	return f, err
}

func saveChange(home, id string, f FileChange) error {
	dir := changeDir(home, id)
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(f.Path))))
	prev, err := loadChange(path)
	if err == nil {
		f.Before, f.Created = prev.Before, prev.Created
	} else if !os.IsNotExist(err) {
		return err
	}
	if f.Before == f.After && f.Created == f.Deleted {
		if err != nil {
			return nil
		}
		return os.Remove(path)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return writeAtomic(path, string(b))
}

func (f FileChange) unified(ctx context.Context, name string) (string, error) {
	from, to := "a/"+name, "b/"+name
	if f.Created {
		from = "/dev/null"
	}
	if f.Deleted {
		to = "/dev/null"
	}
	if f.Before == f.After {
		return "--- " + from + "\n+++ " + to, nil
	}
	old, err := os.CreateTemp("", "gior-diff-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(old.Name())
	_, err = old.WriteString(f.Before)
	if closeErr := old.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "diff", "-u", "-L", from, "-L", to, old.Name(), "-")
	cmd.Stdin = strings.NewReader(f.After)
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
		return string(out), nil // diff returns 1 when files differ.
	}
	return "", err
}

func sessionChanges(home string) func(g.CallContext, []any) (any, error) {
	return func(c g.CallContext, args []any) (any, error) {
		if c.Package != "__builtin-client" || c.Session == nil {
			return nil, fmt.Errorf("reserved callback")
		}
		dir := changeDir(home, c.Session.ID)
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		files := []any{}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".json") || len(args) > 0 && args[0] != entry.Name() {
				continue
			}
			f, err := loadChange(filepath.Join(dir, entry.Name()))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			name, err := filepath.Rel(c.Session.CWD, f.Path)
			if err != nil {
				name = f.Path
			}
			if len(args) > 0 {
				return f.unified(c.Context, name)
			}
			removed, added, exact := LineChanges(c.Context, f.Before, f.After)
			if !exact {
				patch, err := f.unified(c.Context, name)
				if err != nil {
					return nil, err
				}
				_, body, _ := strings.Cut(patch, "\n@@")
				removed, added = strings.Count(body, "\n-"), strings.Count(body, "\n+")
			}
			if err := c.Context.Err(); err != nil {
				return nil, err
			}
			files = append(files, object{"id": entry.Name(), "name": name, "added": added, "removed": removed})
		}
		if len(args) > 0 {
			return nil, nil
		}
		return files, nil
	}
}

// LineChanges counts removed and added lines for session and turn summaries.
// Myers distance needs only the current frontier to count inserted/deleted lines.
// Bound work for wholesale rewrites; never delay a turn for a pathological diff.
func LineChanges(ctx context.Context, before, after string) (int, int, bool) {
	if before == after {
		return 0, 0, true
	}
	if strings.Count(before, "\n")+strings.Count(after, "\n") > 250000 {
		return 0, 0, false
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
		return n, m, true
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
				return (d + n - m) / 2, (d + m - n) / 2, true
			}
		}
	}
	return n, m, false
}
