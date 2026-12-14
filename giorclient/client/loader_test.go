package client

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginRootsAndTrust(t *testing.T) {
	ctx := t.Context()
	home, cwd := t.TempDir(), t.TempDir()
	put := func(root, name, value string) {
		t.Helper()
		dir := filepath.Join(root, "plugins", name)
		if err := os.MkdirAll(filepath.Join(dir, "util"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "init.lua"), []byte(`require('gior').data.update('loaded',require('util'))`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "util", "init.lua"), []byte(`return '`+value+`'`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(home, "a", "global")
	put(filepath.Join(cwd, ".gior"), "a", "local")
	opts := Options{Home: home, CWD: cwd, Mode: "tui"}
	open := func(o Options) *Client {
		c, e := Open(ctx, o)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	c := open(opts)
	check := func(c *Client, want string) {
		v, e := c.Data(ctx, "loaded")
		if e != nil || v != want {
			t.Fatal(e, v, want)
		}
	}
	if !c.NeedsTrust {
		t.Fatal("missing trust prompt")
	}
	check(c, "global")
	if e := c.Trust(ctx, true); e != nil {
		t.Fatal(e)
	}
	check(c, "local")
	if len(c.Plugins()) != 1 {
		t.Fatal(c.Plugins())
	}
	if open(opts).NeedsTrust {
		t.Fatal("forgot trust")
	}
	if e := c.Trust(ctx, false); e != nil {
		t.Fatal(e)
	}
	check(c, "global")
	opts.Mode = "rpc"
	check(open(opts), "local")
	opts.NoPlugins = true
	if len(open(opts).Plugins()) != 0 {
		t.Fatal("unexpected plugin")
	}
	if _, e := os.Stat(filepath.Join(cwd, ".gior", "main.db")); !os.IsNotExist(e) {
		t.Fatal("unexpected local db")
	}
	opts.NoPlugins = false
	opts.CWD = filepath.Join(cwd, "sub")
	if err := os.Mkdir(opts.CWD, 0700); err != nil {
		t.Fatal(err)
	}
	check(open(opts), "global")
}
func TestOfficialPlugins(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	root, err := filepath.Abs("../../plugins")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(root, filepath.Join(home, "plugins")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("REX_PANE_ID", "")
	c, err := Open(ctx, Options{Mode: "tui", Home: home, CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Plugins(), ","); got != "autorename,herdr,local,rex,skills" {
		t.Fatal(got)
	}
}
