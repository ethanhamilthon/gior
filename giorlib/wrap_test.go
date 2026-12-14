package giorlib

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWrap(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	if err := os.WriteFile(filepath.Join(dir, "input"), []byte("a\nb\nc"), 0600); err != nil {
		t.Fatal(err)
	}
	var h tools
	err := h.init(ctx, dir, Info{CWD: dir}, `
 local g=require('gior')
 assert(not pcall(g.wrap,'notRegistered',function() end))
 g.fn('twice',function(x) return x*2 end)
 g.wrap('twice',function(next,x) return next(x)+1 end)
 g.wrap('twice',function(next,x) return next(x)*3 end)
 g.wrap('read',function(next,path,...) return next('input',...):upper() end)
 g.wrap('write',function(next,path,data) if path=='blocked' then return 'no' end;return next(path,data) end)
 g.wrap('edit',function(next,...) return next(...) end)
 g.wrap('docs',function(next,...) return next(...) end)
 g.wrap('sh',function() error('denied') end)
 g.wrap('print',function(next,...) return next('prefix',...) end)
 g.wrap('io.write',function(next,...) return next(...) end)
 `, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.close()
	if err := h.repl.Exec(ctx, `
 assert(not package and not require)
 assert(twice(2)==15 and read('ignored',2,1)=='B')
 assert(read('ignored',2)=='B\nC' and read('ignored',nil,1)=='A' and read('ignored',4)=='')
 assert(write('blocked','abc')=='no')
 write('ok','abc');edit('ok','b','d')
 assert(docs():find('Plugin function: twice') and not docs():find('Plugin function: read'))
 local ok,err=pcall(sh,'false');assert(not ok and err:find('denied'))
 print(12,nil,{1,2});assert(not io)
 `); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "prefix\t12\tnil\t[1,2]\n" {
		t.Fatal(h.out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "blocked")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "ok")); err != nil || string(b) != "adc" {
		t.Fatal(string(b), err)
	}
}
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
func TestRestrictedAgentREPL(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "init.lua"), []byte(`error('user init ran')`), 0600); err != nil {
		t.Fatal(err)
	}
	a, _, err := Start(ctx, Options{Home: home, NoPlugins: true, ExcludeBuiltins: []string{"sh", "write"}, Lua: `assert(io and os);require('gior').wrap('sh',function() return true end)`})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.tools.repl.Exec(ctx, `assert(not os and not io and not package and not require and not debug and not load and not dofile and not loadfile and not _host)
assert(not sh and not write and not edit and read and docs)`); err != nil {
		t.Fatal(err)
	}
}
