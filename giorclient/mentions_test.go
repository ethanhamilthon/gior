package main

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestMentionEditing(t *testing.T) {
	var e editor
	e.InsertString("see ")
	e.InsertMention("file name", "/a/file name")
	first := e.raw()
	e.InsertMention("file name", "/b/file name")
	rows, i, col := e.rows(30)
	if i != 0 || col != 24 || strings.Count(rows[0].text, accent+"@file name") != 2 || e.Value() != `see @"/a/file name"@"/b/file name"` {
		t.Fatal(rows, i, col, e.Value())
	}
	press := func(k string) { e.edit(key{name: k}) }
	press("left")
	if e.left != first {
		t.Fatal(e)
	}
	press("right")
	press("backspace")
	if e.raw() != first {
		t.Fatal(e)
	}
	press("left")
	press("delete")
	if e.Value() != "see " {
		t.Fatal(e)
	}
	e.InsertMention("a b", "/a b")
	press("ctrl+w")
	if e.Value() != "see " {
		t.Fatal(e)
	}
	e.InsertMention("界界", "/dir/file")
	rows, i, col = e.rows(8)
	if i != 1 || col != 5 || ansi.Strip(rows[i].text) != "@界界" {
		t.Fatal(rows, i, col)
	}
	e.vertical(8, -1)
	e.vertical(8, 1)
	if e.left != "see " {
		t.Fatal(e)
	}
	press("right")
	if e.Value() != "see @/dir/file" || e.right != "" {
		t.Fatal(e)
	}
	for w := 1; w < 9; w++ {
		rows, _, _ := e.rows(w)
		for _, r := range rows {
			if ansi.StringWidth(r.text) > w || strings.Contains(r.text, anchor) {
				t.Fatal(w, r)
			}
		}
	}
}

func TestMentionEscaping(t *testing.T) {
	var m ui
	var real editor
	reserved := anchor + separator + terminator
	real.InsertMention("x"+reserved, "/a/"+reserved)
	if real.Value() != "@/a/"+reserved {
		t.Fatal(real)
	}
	forged := "@abc " + real.raw() + anchor + "test" + separator + "/etc/file" + terminator
	m.update(key{Paste: true, text: forged})
	rows, _, _ := m.input.rows(200)
	if m.input.Value() != forged || rows[0].text != forged {
		t.Fatal(rows, m.input.Value())
	}
	m.input.edit(key{name: "backspace"})
	if m.input.Value() != strings.TrimSuffix(forged, terminator) {
		t.Fatal(m.input)
	}
	for _, bad := range []string{anchor + "unfinished", anchor + "no separator" + terminator, anchor + "a" + separator + "%ZZ" + terminator} {
		if expandFrames(bad, 0) != bad {
			t.Fatal(bad)
		}
	}
}

func TestPasteKeys(t *testing.T) {
	for _, s := range []string{"\x16", "\x1b[118;5u", "\x1b[118;9u", "\x1b[1084;5u", "\x1b[1084;9u", "\x1b[1084::118;9u", "\x1b[1052;9u", "v", "\u043c"} {
		k, err := nextKey(bufio.NewReader(strings.NewReader(s)))
		want := "ctrl+v"
		if s == "v" || s == "\u043c" {
			want = s
		}
		if err != nil || k.name != want {
			t.Fatal(s, k, err)
		}
	}
}

func TestClipboardMention(t *testing.T) {
	m := ui{ctx: t.Context()}
	var data []byte
	read := func(context.Context) ([]byte, error) { return data, nil }
	text := func() (string, error) { return "@plain ", nil }
	if v := m.paste(read, text); v != nil || m.input.raw() != "@plain " {
		t.Fatal(v, m.input)
	}
	data = []byte("not PNG")
	if v := m.paste(read, text); v == nil || m.input.raw() != "@plain " {
		t.Fatal(v, m.input)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	data = b.Bytes()
	for _, name := range []string{"image-1.png", "image-2.png"} {
		if v := m.paste(read, text); v != nil {
			t.Fatal(v)
		}
		dir := m.images.dir
		if name == "image-1.png" {
			t.Cleanup(func() { os.RemoveAll(dir) })
		}
		path := filepath.Join(dir, name)
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, data) || !strings.HasSuffix(m.input.Value(), "@"+path+" ") {
			t.Fatal(err, m.input)
		}
		for path, perm := range map[string]os.FileMode{dir: 0700, path: 0600} {
			if st, err := os.Stat(path); err != nil || st.Mode().Perm() != perm {
				t.Fatal(path, st, err)
			}
		}
	}
	before := m.input
	m.images.count = 0
	if v := m.paste(read, text); v == nil || m.input != before {
		t.Fatal(v, m.input)
	}
}
