# The agent's Lua VM and its helpers

Each session has its own persistent Lua 5.4 VM: globals stay between `lua` tool calls, until
the session ends or the user runs `/reload`. A call times out after 120 seconds, its output
is cut at 30000 bytes, and the user can interrupt it.

Globals on top of the Lua standard library (`print` and `io.write` go to the tool output):
- `fs.read/write/append/delete/edit/grep`: files, see the system prompt.
- `sh(cmd, opts)`: run a bash command; `{spawn = true}` runs it in the background.
- `spawn.list()`, `spawn.get(id)`, `spawn.kill(id)`: background commands.
- `docs(topic)`: these docs; `docs()` lists the topics.

The user config may add, replace or remove globals (`docs("define")`), so a helper may
behave differently from what the system prompt says.

## Startup options
`local t = require("tuse")` exposes only read-only metadata in the agent VM:
`t.mode`, `t.paths.config` and `t.paths.db`. Mode defaults to `tui` for the terminal
or `headless` for `tuse rpc`; `--mode` overrides it without changing transport.
Startup options are not read from or exported to the process environment.
