package client

import (
	g "github.com/ethanhamilthon/gior/giorlib"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageTrustAndCommands(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	ctx := t.Context()
	plugin := func(root, src string) {
		dir := filepath.Join(root, "plugins", "test")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "init.lua"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	plugin(home, `local c=require('client');assert(c.json_decode(c.json_encode({n=2})).n==2);return {value=42}`)
	plugin(filepath.Join(cwd, ".gior"), `assert(require('plugin-test').value==42);local g=require('gior');g.command(function() for _,c in ipairs(g.commands()) do if c.name=='effort' then c.run() end end end,{ns='test',name='nested',desc='test'})`)
	o := Options{Home: home, CWD: cwd, Mode: "tui", Module: g.Module{"pick": func(g.CallContext, []any) (any, error) { return 3, nil }, "render": func(g.CallContext, []any) (any, error) { return nil, nil }}}
	c, e := Open(ctx, o)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if !c.NeedsTrust || len(c.Commands()) != 3 {
		t.Fatal(c.Plugins())
	}
	if e = c.Trust(ctx, true); e != nil {
		t.Fatal(e)
	}
	if e = c.Reload(ctx); e != nil {
		t.Fatal(e)
	}
	if c.NeedsTrust || len(c.Commands()) != 4 {
		t.Fatal(c.Plugins())
	}
	if e = c.Select(ctx, o); e != nil {
		t.Fatal(e)
	}
	if e = c.Commands()[3].Run(c.Info().ID).Wait(); e != nil {
		t.Fatal(e)
	}
	c.Refresh(ctx)
	if c.Info().Effort != "medium" {
		t.Fatal(c.Info())
	}
}
