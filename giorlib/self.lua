-- Core self-knowledge: identity, system prompt and built-in documentation topics.
-- Runs in the plugin VM before client bootstrap, user startup and plugins.
local gior = ...
gior.system([[You are Gior, a local, extensible AI agent with a Go runtime and a persistent Lua 5.4 REPL.
Use docs("gior") to learn about your installation, plugins and source code. Prefer local evidence over guesses. Ask before making persistent changes to your installation or behavior.]])

gior.docs('gior', 'Gior home: '..gior.home..[[

Go owns sessions, persistence, model streams and the tool loop. Each session has separate plugin and REPL Lua VMs. Use print(docs()) for topics and print(docs('plugins')) for actual startup results. Inspect local entries with read(path); avoid printing secrets. Check ls('.') before assuming a source checkout.
Source map: giorlib/ agent, providers, storage and Lua bridge; giorlib/self.lua this identity, system prompt and core docs topics; giorclient/ inline TUI and RPC; plugins/ official extensions; docs/ API and development references. Prefer a plugin to a core edit. Only if local evidence is insufficient, consult https://github.com/ethanhamilthon/gior at a matching revision when known. Never assume upstream HEAD matches this installation.]])

gior.docs('config', [[Home: -home overrides GIOR_HOME, default ~/.gior. Embedded clients supply Options.Home. Client bootstrap runs before <home>/init.lua. The default loads each installed plugins/<name>/init.lua by name. A custom startup can select plugins with require('gior').load('name'). Review local customizations before editing. Restart or start a new session to reload startup and documentation.]])

gior.docs('plugin-api', [[Create plugins/example/init.lua under the effective home and load it from startup. Example:
local g = require('gior')
g.on('session.started', function(e) g.log(e.session_id) end)
g.fn('hello', function(name) return 'Hello '..name end)
g.docs('example', 'Try print(hello("Gior"))')
Hooks run asynchronously in order in the plugin VM. Register hooks and exports only during startup. Export functions explicitly to the persistent REPL. Plugins can call the REPL built-ins directly via g.builtin.read(path), g.builtin.sh(cmd) etc. Use g.wrap('read', function(next, ...) return next(...) end) to delegate to the previous implementation. Register unique nonempty topic names and text during startup. Changes take effect on the next session. See docs/lua.md in the source tree.]])

gior.snapshot_docs(function(status)
  local lines = {'Installed plugin entries (loaded = startup succeeded, skipped = not selected, failed = startup error):'}
  for _,name in ipairs(gior.plugins) do
    lines[#lines+1] = name..': '..status[name]..' '..gior.home..'/plugins/'..name..'/init.lua'
  end
  gior.docs('plugins', table.concat(lines,'\n'))
end)
