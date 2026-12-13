package giorlib

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

func stringsOption(value any, fallback string) ([]string, error) {
	switch x := value.(type) {
	case nil:
		return []string{fallback}, nil
	case string:
		return []string{x}, nil
	case []any:
		var result []string
		for _, v := range x {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("expected a list of strings")
			}
			result = append(result, s)
		}
		return result, nil
	case map[string]any:
		if len(x) == 0 {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("expected string or list of strings")
}

func (t *tools) walk(ctx context.Context, roots, patterns []string, basename bool, visit func(string, string) error) error {
	for _, p := range patterns {
		if !doublestar.ValidatePattern(p) {
			return fmt.Errorf("invalid glob %q", p)
		}
	}
	seen := map[string]bool{}
	for _, r := range roots {
		root := t.path(r)
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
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
			if !d.Type().IsRegular() || seen[path] {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if rel == "." {
				rel = d.Name()
			}
			for _, p := range patterns {
				target := filepath.ToSlash(rel)
				if basename && !strings.Contains(p, "/") {
					target = d.Name()
				}
				if doublestar.MatchUnvalidated(p, target) {
					name, err := filepath.Rel(t.cwd, path)
					if err != nil {
						return err
					}
					if len(roots) > 1 {
						seen[path] = true
					}
					return visit(path, name)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *tools) glob(ctx context.Context, pattern string) (any, error) {
	var names []any
	err := t.walk(ctx, []string{"."}, []string{strings.TrimPrefix(pattern, "./")}, false, func(_, name string) error { names = append(names, name); return nil })
	slices.SortFunc(names, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	return names, err
}

func (t *tools) grep(ctx context.Context, pattern string, opts map[string]any) (any, error) {
	if opts["ignore_case"] == true {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	roots, err := stringsOption(opts["path"], ".")
	if err != nil {
		return nil, err
	}
	patterns, err := stringsOption(opts["glob"], "*")
	if err != nil {
		return nil, err
	}
	if len(patterns) == 1 && patterns[0] == "" {
		patterns[0] = "*"
	}
	limit, _ := opts["limit"].(int64)
	if limit <= 0 {
		limit = 200
	}
	margin := func(key string) int64 {
		n, ok := opts[key].(int64)
		if !ok {
			n, _ = opts["context"].(int64)
		}
		return max(n, 0)
	}
	before, after := margin("before"), margin("after")
	var b strings.Builder
	var files []any
	filesOnly := opts["files_only"] == true
	done := fmt.Errorf("match limit reached")
	err = t.walk(ctx, roots, patterns, true, func(path, name string) error {
		data, err := os.ReadFile(path)
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			return err
		}
		lines := strings.Split(string(data), "\n")
		next := 0
		for i, line := range lines {
			if i%128 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if !re.MatchString(line) {
				continue
			}
			if filesOnly {
				files = append(files, name)
			} else {
				start := i - int(min(before, int64(i)))
				end := i + int(min(after, int64(len(lines)-1-i)))
				for j := max(next, start); j <= end; j++ {
					fmt.Fprintf(&b, "%s:%d:%s\n", name, j+1, lines[j])
				}
				next = end + 1
			}
			limit--
			if limit == 0 {
				return done
			}
			if filesOnly {
				break
			}
		}
		return nil
	})
	if err == done {
		err = nil
	}
	if filesOnly {
		return files, err
	}
	return b.String(), err
}
