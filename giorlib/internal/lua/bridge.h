#include <lua.h>
#include <lauxlib.h>
#include <lualib.h>
#include <stdlib.h>
#include <stdint.h>
#if LUA_VERSION_NUM != 504
#error Lua 5.4 required
#endif
void setup(lua_State*, uintptr_t);
int gior_interrupted(lua_State*);
void gior_patterns(lua_State*);
int runlua(lua_State*, const char*, size_t, int);
