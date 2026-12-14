# Lua packages

Each package has one trusted Lua VM. `require('util.format')` resolves `util/format.lua` then `util/format/init.lua` in this package only. Modules are cached in `package.loaded`. Built-in `gior` and supplied Go modules take precedence. The client provides `client` and one of `tui`, `rpc`, `acp`.

```lua
local g = require('gior')
g.fn('double', function(n) return n*2 end)
g.instruction('arithmetic', 'double(n) returns twice n.')
g.skill({name='example',desc='Example workflow',body='Use print(double(21)).'})
g.on('turn.finished', function(e)
  g.data.update('example:last', {id=e.session_id, status=e.text})
end)
```

Registrations are init-only. `fn`, `instruction` and `skill` use last registration wins. Instructions preserve first position; pass nil to remove, or a function evaluated for each turn. The system prompt is instructions followed by skill names and descriptions. `fn` adds no automatic documentation. The session REPL has `print`, `skill(name)` and registered functions, but no package, require, io, os, debug or source loaders. REPL globals survive turns and reloads in one runtime only. After state loss a user-role reset notice precedes the next input.

- `g.call.name(...)` calls a registered function, including another package's function, with the same session context. Host operations can suspend the calling coroutine. Lua execution in a VM is serialized; variables may change between yields. Blocking native Lua I/O blocks that VM.
- `g.on(name, fn)` is asynchronous, not middleware. Hooks are ordered per package. Examples: `session.created`, `session.updated`, `turn.started`, `prompt`, `step.started`, `tool.started`, `tool.finished`, `step.finished`, `turn.error`, `turn.cancelled`, `turn.finished`, `app.quit`. No token deltas. `e.kind`, `e.text`, `e.session`, `e.session_id`, `e.turn_id` describe the event. Shutdown allows 500 ms total for hook queues, then cancels work.
- `g.data.get(key)`, `g.data.list()`, `g.data.update(key,value)` store shared JSON. Nil deletes. Prefix keys to avoid collisions. This is not private storage.
- `g.session.get([id])`, `g.session.list({all=true})`, `g.session.update({id=...,title=...,provider=...,model=...,effort=...})`. By default use the calling session and its CWD. No message history API. Provider, model and effort changes take effect next turn.
- `g.provider.create({name=...,protocol=...,url=...,key=...})`, `update(table)`, `delete(name)`, `list()`. `local models, errors = g.models()` queries providers in parallel without caching. Pass a provider name to restrict it.
- `local text, usage = g.llm({prompt='...',system='...',images={},provider='...',model='...',effort='none'})`. No tools, conversation history or `messages`. Omit model settings to inherit from the session. Catch errors with `pcall`.
- `require('client')`: `read`, `write`, `append`, `edit`, `remove`, `ls`, `glob`, `grep`, `sh`, `encode_json`, `decode_json`, `send_image`. `send_image(path)` steers the active turn and is registered as `view`. `excluded(name)` controls built-in registration only.
- `require('tui').tag(label,path)` adds an @ picker entry. `require('rpc').emit(method,params)` sends a notification. `require('acp').emit(params)` sends a session update.

Built-in packages load first, then global and local packages in lexical order within each group. Use `/reload` or RPC `reload` after changing source. Modules and VM globals in packages are rebuilt. The five packages under `plugins/` are ordinary installable examples.
