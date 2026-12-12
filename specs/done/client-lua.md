# Client Lua bootstrap

On each Start (including resume), register gior then client as require-only modules in the plugin VM. Options.Package is a LuaPackage mapping names to LuaFunction callbacks (context.Context, []any) (any, error); nil gives an empty module. Use the existing host bridge. Run Options.Lua source before user init.lua or fallback plugins. Fail Start on source errors. Neither option is persisted. Keep the REPL separate. Migrate bundled startup, all official plugins and documentation away from global gior. Test order, errors, resume and isolation; run race tests, vet and build.
