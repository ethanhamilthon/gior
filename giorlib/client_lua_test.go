package giorlib

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientBootstrap(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	dir := filepath.Join(home, "plugins", "sample")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(home, "init.lua"): `assert(ready); require("gior").load("sample")`,
		filepath.Join(dir, "init.lua"): `local client = require("client")
 require("gior").mentions(function() return {value=client.echo(ready)} end)`,
	}
	for path, source := range files {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	o := Options{Home: home, Lua: `assert(not gior and not client and not ready)
 local g = require("gior")
 local c = require("client")
 assert(g.session().id and c.echo(42)==42)
 ready = "first"`, Package: LuaPackage{"echo": func(ctx context.Context, args []any) (any, error) { return args[0], ctx.Err() }}}
	a, _, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	o.ID = a.Info().ID
	items, err := a.Mentions(ctx)
	a.Close()
	if err != nil || items["value"] != "first" {
		t.Fatal(items, err)
	}
	o.Package = nil
	o.Lua = `local c=require("client"); assert(next(c)==nil and not ready); ready="resumed"; c.echo=function(x) return x end`
	a, _, err = Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	items, err = a.Mentions(ctx)
	if err != nil || items["value"] != "resumed" {
		t.Fatal(items, err)
	}
}

func TestClientLuaErrors(t *testing.T) {
	for source, want := range map[string]string{`local =`: "Options.Lua", `error("bootstrap failed")`: "bootstrap failed", `require("client").fail()`: "callback failed"} {
		a, _, err := Start(t.Context(), Options{Home: t.TempDir(), Lua: source, Package: LuaPackage{"fail": func(context.Context, []any) (any, error) { return nil, errors.New("callback failed") }}})
		if a != nil {
			a.Close()
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", source, err)
		}
	}
}

func TestClientREPLIsolation(t *testing.T) {
	var h tools
	ctx := t.Context()
	defer h.close()
	if err := h.init(ctx, t.TempDir(), Info{}, `require("gior").repl_function("explicit",require("client").name)`, LuaPackage{"name": func(context.Context, []any) (any, error) { return "example", nil }}); err != nil {
		t.Fatal(err)
	}
	if err := h.repl.Exec(ctx, `assert(not gior and not client and not package.loaded.gior and not package.loaded.client); assert(explicit()=="example")`); err != nil {
		t.Fatal(err)
	}
}
