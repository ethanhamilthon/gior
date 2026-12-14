package client

import (
	"os"
	"path/filepath"
	"testing"
)

func obj(v any) object { return v.(object) }
func str(v any) string { return v.(string) }
func TestWriteAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0700); err != nil {
		t.Fatal(err)
	}
	old, _ := os.Stat(path)
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(path+".link", "new"); err != nil {
		t.Fatal(err)
	}
	now, err := os.Stat(path)
	if err != nil || os.SameFile(old, now) || now.Mode().Perm() != 0700 {
		t.Fatal(now, err)
	}
}
func TestStreamingGrep(t *testing.T) {
	h := tools{cwd: t.TempDir()}
	for name, data := range map[string]string{"a": "hit\nlate\x00", "b": "x\nhit\nhit\ny\nz"} {
		if err := os.WriteFile(h.path(name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.grep(t.Context(), "hit", object{"context": int64(1), "limit": int64(2)})
	if err != nil || got != "b:1:x\nb:2:hit\nb:3:hit\nb:4:y\n" {
		t.Fatal(got, err)
	}
}
func TestShellLimit(t *testing.T) {
	v, err := new(tools).shell(t.Context(), "head -c 4194305 /dev/zero; echo ok >&2", nil)
	if err != nil || obj(v)["truncated"] != true || len(str(obj(v)["out"])) != 4<<20 || obj(v)["err"] != "ok\n" || obj(v)["code"] != 0 {
		t.Fatal(err)
	}
}
func TestShellTimeout(t *testing.T) {
	v, err := new(tools).shell(t.Context(), "printf partial; sleep 5", object{"timeout": int64(1)})
	if err != nil || obj(v)["timeout"] != true || obj(v)["out"] != "partial" || obj(v)["code"] != 124 {
		t.Fatal(v, err)
	}
}
