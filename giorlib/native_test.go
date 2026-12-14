package giorlib

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeHelpers(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("src", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	var h tools
	ctx := t.Context()
	if err := h.init(ctx, t.TempDir(), Info{CWD: dir}, `local g=require('gior')
 local a=g.builtin
 assert(a.encode_json(a.decode_json('[null,[],{}]'))=='[null,[],{}]')
 a.append('temp','text'); assert(a.ls()[2]=='temp'); a.remove('temp')
 g.wrap('glob',function(next,p) return next(p) end)`, nil); err != nil {
		t.Fatal(err)
	}
	defer h.close()
	for _, code := range []string{`
 append('src/x_test.go','func Start')
 append('src/x_test.go','()\nnext\nnext\nend')
 write('top.go','func Start()')
 write('.git/file.go','func Start()')
 write('src/data.lua','next')
 assert(encode_json(ls())=='[".git/","link","src/","top.go"]')
 assert(encode_json(glob('**/*.go'))=='["src/x_test.go","top.go"]')
 assert(encode_json(glob('*.go'))=='["top.go"]')
 assert(encode_json(glob('**/*.txt'))=='[]')
 assert(not pcall(glob,'['))
 assert(not pcall(remove,'src'))
 remove('link'); assert(not pcall(remove,'link'))
 assert(read(glob('**/*_test.go')[1],1,1)=='func Start()')
 append('tmp/empty/file','');remove('tmp/empty/file');remove('tmp/empty');remove('tmp')`, `
 local paths={'src','.', 'top.go'}
 assert(encode_json(grep('start',{path=paths,glob={'**/*.go','*.lua'},ignore_case=true,files_only=true}))=='["src/x_test.go","top.go"]')
 assert(grep('Start',{path=paths,limit=1})=='src/x_test.go:1:func Start()\n')
 assert(grep('next',{path='src',glob='*.go',context=2,before=0,after=1})=='src/x_test.go:2:next\nsrc/x_test.go:3:next\nsrc/x_test.go:4:end\n')
 assert(#grep('next',{files_only=true,limit=1})==1)
 assert(not pcall(grep,'foo',{glob='['}))`, `
 local json='[9007199254740993,1.5,true,false,"x",null,[],{},{"k":null}]'
 local data=decode_json(json)
 assert(data[6]==decode_json('null') and encode_json(data)==json)
 assert(encode_json({})=='{}' and encode_json(nil)=='null')
 for _,bad in ipairs({'','[','true true','null garbage'}) do assert(not pcall(decode_json,bad)) end
 local cycle={};cycle.self=cycle
 for _,bad in ipairs({cycle, print, {[2]=1}, {1,k=2}, math.huge}) do assert(not pcall(encode_json,bad)) end
 assert(sh('printf ok').out=='ok')`} {
		if err := h.repl.Exec(ctx, code); err != nil {
			t.Fatalf("%v: %s", err, code)
		}
	}
}
