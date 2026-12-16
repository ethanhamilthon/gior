#include "bridge.h"
#include "_cgo_export.h"
static uintptr_t owner(lua_State *L) { return *(uintptr_t*)lua_getextraspace(L); }
int gior_interrupted(lua_State *L) { return cancelled(owner(L)); }
static void check(lua_State *L, lua_Debug *ar) {
    if (cancelled(owner(L))) luaL_error(L, "interrupted");
}
void setup(lua_State *L, uintptr_t h) {
    *(uintptr_t*)lua_getextraspace(L) = h;
    luaL_openlibs(L);
    gior_patterns(L);
}
int runlua(lua_State *L, const char *s, size_t len, int nargs) {
    lua_sethook(L, check, LUA_MASKCOUNT, 10000);
    int rc = luaL_loadbufferx(L,s,len,"gior","t");
    if (!rc) {
        lua_insert(L,1);
        rc = lua_pcall(L,nargs,1,0);
    }
    lua_sethook(L,NULL,0,0);
    if (rc && lua_type(L,-1)!=LUA_TSTRING) lua_pushliteral(L,"non-string Lua error");
    return rc;
}
