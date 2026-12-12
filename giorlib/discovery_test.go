package giorlib

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscovery(t *testing.T) {
	for _, custom := range []bool{false, true} {
		home := t.TempDir()
		cwd := t.TempDir()
		ctx := t.Context()
		put := func(name, body string) {
			path := filepath.Join(home, name)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		self, err := os.ReadFile("../plugins/self/init.lua")
		if err != nil {
			t.Fatal(err)
		}
		put("plugins/self/init.lua", string(self))
		put("plugins/quiet/init.lua", "return")
		put("plugins/broken/init.lua", "error('private error')")
		put("plugins/zlate/init.lua", `require('gior').docs('late','late topic')`)
		if custom {
			put("init.lua", `local g=require('gior');g.docs('memory','lookup');assert(not pcall(g.docs,'memory','replace'));assert(not pcall(g.docs,'read','replace'));assert(not pcall(g.docs,42,'test'));assert(not pcall(g.docs,'foo',' '))`)
		}
		var h tools
		if err := h.init(ctx, home, Info{CWD: cwd}, "", nil); err != nil {
			t.Fatal(err)
		}
		defer h.close()
		if strings.Contains(h.system, "You are Gior") == custom || strings.Contains(h.system, "Source map:") {
			t.Fatal(h.system)
		}
		code := `assert(docs('read'):match('read'));assert(docs('commands')=='No documentation for commands');local prev='';for k in docs():match('Topics: (.*)'):gmatch('[^, ]+') do assert(prev<k);prev=k end;`
		if custom {
			code += `assert(docs('memory')=='lookup');assert(docs('late')=='No documentation for late')`
		} else {
			code += `local p=docs('plugins');assert(p:find('quiet: loaded') and p:find('broken: failed') and not p:find('private error'));assert(docs('late')=='late topic');assert(docs('gior'):find('Source map:'))`
		}
		if err := h.repl.Exec(ctx, code); err != nil {
			t.Fatal(err)
		}
	}
}
