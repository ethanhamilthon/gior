// Package lua owns the native Lua boundary. VMs are used serially.
package lua

/*
#cgo !staticlua pkg-config: lua5.4
#include "bridge.h"
static const char *arrayName(void) {return "gior.array";}
static int isArray(lua_State *L,int idx) {
 if(!lua_getmetatable(L,idx)) return 0;
 luaL_getmetatable(L,arrayName());
 int same=lua_rawequal(L,-1,-2);
 lua_pop(L,2);
 return same;
}
*/
import "C"
import (
	"context"
	"errors"
	"fmt"
	"runtime/cgo"
	"unsafe"
)

// Null preserves JSON null in tables, where Lua nil would delete the key.
type Null struct{}

func (Null) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

type Host func(context.Context, []any) (any, error)
type VM struct {
	l      *C.lua_State
	handle cgo.Handle
	ctx    context.Context
	host   Host
}

func New(host Host) *VM {
	v := &VM{l: C.luaL_newstate(), ctx: context.Background(), host: host}
	v.handle = cgo.NewHandle(v)
	C.setup(v.l, C.uintptr_t(v.handle))
	return v
}
func (v *VM) Close() { C.lua_close(v.l); v.handle.Delete() }
func push(l *C.lua_State, v any) {
	switch x := v.(type) {
	case string:
		p := C.CString(x)
		C.lua_pushlstring(l, p, C.size_t(len(x)))
		C.free(unsafe.Pointer(p))
	case bool:
		b := 0
		if x {
			b = 1
		}
		C.lua_pushboolean(l, C.int(b))
	case float64:
		C.lua_pushnumber(l, C.lua_Number(x))
	case int:
		C.lua_pushinteger(l, C.lua_Integer(x))
	case int64:
		C.lua_pushinteger(l, C.lua_Integer(x))
	case Null:
		C.lua_pushlightuserdata(l, nil)
	case []any:
		C.lua_createtable(l, C.int(len(x)), 0)
		C.luaL_newmetatable(l, C.arrayName())
		C.lua_setmetatable(l, -2)
		for i, val := range x {
			push(l, val)
			C.lua_rawseti(l, -2, C.lua_Integer(i+1))
		}
	case map[string]any:
		C.lua_createtable(l, 0, C.int(len(x)))
		for k, val := range x {
			push(l, k)
			push(l, val)
			C.lua_rawset(l, -3)
		}
	default:
		C.lua_pushnil(l)
	}
}
func value(l *C.lua_State, i C.int, depth int, seen map[unsafe.Pointer]bool) (any, error) {
	switch C.lua_type(l, i) {
	case C.LUA_TLIGHTUSERDATA:
		if C.lua_touserdata(l, i) == nil {
			return Null{}, nil
		}
	case C.LUA_TNIL:
		return nil, nil
	case C.LUA_TBOOLEAN:
		return C.lua_toboolean(l, i) != 0, nil
	case C.LUA_TNUMBER:
		if C.lua_isinteger(l, i) != 0 {
			return int64(C.lua_tointegerx(l, i, nil)), nil
		}
		return float64(C.lua_tonumberx(l, i, nil)), nil
	case C.LUA_TSTRING:
		var n C.size_t
		p := C.lua_tolstring(l, i, &n)
		return C.GoStringN(p, C.int(n)), nil
	case C.LUA_TTABLE:
		ptr := C.lua_topointer(l, i)
		if depth > 32 || seen[ptr] || C.lua_checkstack(l, 4) == 0 {
			return nil, errors.New("cyclic or deeply nested table")
		}
		seen[ptr] = true
		defer delete(seen, ptr)
		idx := C.lua_absindex(l, i)
		m := map[string]any{}
		n := int(C.lua_rawlen(l, idx))
		a := make([]any, n)
		count := 0
		C.lua_pushnil(l)
		for C.lua_next(l, idx) != 0 {
			k, err := value(l, -2, depth+1, seen)
			if err != nil {
				return nil, err
			}
			val, err := value(l, -1, depth+1, seen)
			if err != nil {
				return nil, err
			}
			switch key := k.(type) {
			case string:
				m[key] = val
			case int64:
				if key < 1 || key > int64(n) {
					return nil, errors.New("sparse array")
				}
				count++
				a[key-1] = val
			default:
				return nil, errors.New("invalid key")
			}
			C.lua_settop(l, -2)
		}
		if n > 0 || (len(m) == 0 && C.isArray(l, idx) != 0) {
			if len(m) > 0 {
				return nil, errors.New("mixed table")
			}
			if count != n {
				return nil, errors.New("sparse array")
			}
			return a, nil
		}
		return m, nil
	}
	return nil, errors.New("unsupported Lua value")
}
func (v *VM) Run(ctx context.Context, code string, args ...any) (any, error) {
	return v.run(ctx, code, true, args...)
}

// Exec only captures host output; returned values may include functions, userdata or cycles.
func (v *VM) Exec(ctx context.Context, code string) error {
	_, err := v.run(ctx, code, false)
	return err
}
func (v *VM) run(ctx context.Context, code string, result bool, args ...any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	v.ctx = ctx
	defer C.lua_settop(v.l, 0)
	p := C.CString(code)
	defer C.free(unsafe.Pointer(p))
	if C.lua_checkstack(v.l, C.int(len(args)+128)) == 0 {
		return nil, errors.New("stack overflow")
	}
	for _, a := range args {
		push(v.l, a)
	}
	if C.runlua(v.l, p, C.size_t(len(code)), C.int(len(args))) != 0 {
		return nil, errors.New(C.GoString(C.lua_tolstring(v.l, -1, nil)))
	}
	if !result {
		return nil, ctx.Err()
	}
	return value(v.l, -1, 0, map[unsafe.Pointer]bool{})
}

//export cancelled
func cancelled(h C.uintptr_t) C.int {
	if cgo.Handle(h).Value().(*VM).ctx.Err() != nil {
		return 1
	}
	return 0
}

//export dispatch
func dispatch(h C.uintptr_t, l *C.lua_State) (result C.int) {
	defer func() {
		if r := recover(); r != nil {
			push(l, fmt.Sprint(r))
			result = -1
		}
	}()
	v := cgo.Handle(h).Value().(*VM)
	args := make([]any, int(C.lua_gettop(l)))
	for i := range args {
		x, err := value(l, C.int(i+1), 0, map[unsafe.Pointer]bool{})
		if err != nil {
			push(l, err.Error())
			return -1
		}
		args[i] = x
	}
	if C.lua_checkstack(l, 128) == 0 {
		return -1
	}
	x, err := v.host(v.ctx, args)
	if err != nil {
		push(l, err.Error())
		return -1
	}
	push(l, x)
	return 1
}
