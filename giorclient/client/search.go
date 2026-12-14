package giorlib

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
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

func scanLines(ctx context.Context, path string, visit func(int64, string) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for i := int64(1); ; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := r.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if !visit(i, strings.TrimSuffix(line, "\n")) || err == io.EOF {
			return nil
		}
	}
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
	var b bytes.Buffer
	var files []any
	filesOnly := opts["files_only"] == true
	done := fmt.Errorf("match limit reached")
	err = t.walk(ctx, roots, patterns, true, func(path, name string) error {
		mark, left := b.Len(), limit
		var pending []string
		var tail int64
		err := scanLines(ctx, path, func(i int64, line string) bool {
			if strings.IndexByte(line, 0) >= 0 {
				b.Truncate(mark)
				limit = left
				return false
			}
			if limit > 0 && (!filesOnly || limit == left) && re.MatchString(line) {
				limit--
				for j, s := range pending {
					fmt.Fprintf(&b, "%s:%d:%s\n", name, i-int64(len(pending)-j), s)
				}
				pending = nil
				tail = after
			} else if tail > 0 {
				tail--
			} else {
				if before > 0 && limit > 0 && !filesOnly {
					if int64(len(pending)) == before {
						pending = pending[1:]
					}
					pending = append(pending, line)
				}
				return true
			}
			if !filesOnly {
				fmt.Fprintf(&b, "%s:%d:%s\n", name, i, line)
			}
			return true
		})
		if err != nil {
			return err
		}
		if filesOnly && left != limit {
			files = append(files, name)
		}
		if limit == 0 {
			return done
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
