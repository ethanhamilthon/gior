# The user config: init.lua and the `tuse` module

The user config is a Lua file set by `--config` (default `~/.tuse/init.lua`). It runs once at
startup in its own VM, and again on `/reload`, which first forgets everything it set
(commands, completes, hooks, definitions, `t.client`, the system prompt) and restarts the
agent's VM. `require("foo")` finds `foo.lua` or `foo/init.lua` next to the calling file.

## Organizing your config

Keep `~/.tuse/init.lua` as a list of the features you enable. Give each feature
its own `packages/<name>/init.lua` next to that config. Keep its helpers, scripts
and other assets inside the same package directory.

Requiring a package must do nothing by itself. Its `init.lua` returns a setup
function; put all command registration, hooks and other setup inside that function:

```lua
-- packages/greeting/init.lua
return function(opts)
  local t = require("tuse")
  t.command.hello = function() t.info(opts.message or "Hello!") end
end
```

Call the function once from the main `init.lua`, passing options (or `{}`):

```lua
require("packages/greeting"){}
require("packages/autorename"){model = "gpt-6-luna", provider = "clip", effort = "low"}
```

Remove the call and `/reload` to disable a package. The installer copies the
selected bundled packages into `~/.tuse/packages/` and writes these calls for you.

## Config API

Client Lua (`--load`) runs before the user config, including on reload. `t.mode`,
`t.paths.config` and `t.paths.db` are read-only startup metadata.

The config VM has `fs`, `sh`, `spawn` and `docs` too, and the `tuse` module:

```lua
local t = require("tuse")
t.system = t.system .. "\nAlways answer in English." -- the system prompt of new sessions
t.input = "draft text"   -- the prompt draft in the client (nil clears it)
t.client.lines.output = 3 -- free table of client settings, the client decides what it means
```

Providers are API endpoints, kept in the database (`t.paths.db`) like those added with
`/providers`. `t.provider.name = {...}` adds or replaces one, nil removes it, reading gives
it back (nil if there is none). `protocol` is `openai` (Responses API, the default) or
`anthropic` (Messages API); `api_key` and `headers` (extra HTTP headers) are optional:

```lua
t.provider.openai = {base_url = "https://api.openai.com/v1", api_key = os.getenv("OPENAI_API_KEY")}
t.provider.claude = {base_url = "https://api.anthropic.com/v1", api_key = os.getenv("ANTHROPIC_API_KEY"),
  protocol = "anthropic"}
t.provider.old = nil
```

`t.llm(provider, model, effort, prompt)` waits for a single reply from the named provider
and returns its text (not reasoning). It uses no system prompt, chat history or tools,
does not change the session, and raises a Lua error if the request fails.
For example: `local title = t.llm("openai", "gpt-5", "low", "Suggest a title for: " .. text)`.

More of `t`, each with its own topic:
- `t.session`: the current session, read-only (`docs("session")`),
- `t.command`, `t.complete`, `t.models`: slash commands (switching the model too), text
  snippets and the model list (`docs("commands")`),
- `t.pick`, `t.ask`, `t.info`, `t.error`, `t.render`: talk to the user (`docs("dialogs")`),
- `t.on`: hooks on session events (`docs("hooks")`),
- `t.define`, `t.host`: the agent's globals (`docs("define")`).

Reading or assigning an unknown field of `t` is an error. In the agent VM `require("tuse")` exposes only startup metadata: to change the config, edit the file and ask the user to `/reload`.
