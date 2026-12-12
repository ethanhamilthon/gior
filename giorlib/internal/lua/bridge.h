#include <lua.h>
#include <lauxlib.h>
#include <lualib.h>
#include <stdlib.h>
#include <stdint.h>
#if LUA_VERSION_NUM != 504
#error Lua 5.4 required
#endif
void setup(lua_State*, uintptr_t);
int runlua(lua_State*, const char*, size_t, int);
