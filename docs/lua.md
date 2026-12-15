# Lua packages

One Runtime has two Lua VMs. Trusted packages share one VM with per-package globals and module caches. The restricted agent REPL uses the other, with one environment per session. Host calls suspend their coroutine; other sessions can run. Pure Lua loops or blocking native calls can stall a VM. Standard libraries including debug are available to packages; these environments are not security sandboxes.

`require` looks up `gior` and `client`, private modules (e.g. `util.format` from `util/format.lua` or `util/format/init.lua`), then exports of already loaded packages. Return a table from `init.lua` to expose functions via `require('plugin-git').diff()`. Shared objects are passed by reference. Built-ins (`__builtin-`) load before global plugins (`plugin-`), then project plugins (`local-`). Do not depend on order within a level. Use `/reload` or RPC `reload` to unload and load again.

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

- `g.on(name, fn)` is asynchronous, not middleware. Hooks are ordered per package. Examples: `session.created`, `session.updated`, `turn.started`, `prompt`, `step.started`, `tool.started`, `skill.read` (name in e.text), `tool.finished`, `step.finished`, `turn.error`, `turn.cancelled`, `turn.finished`, `app.quit`. No token deltas. `e.kind`, `e.text`, `e.session`, `e.session_id`, `e.turn_id` describe the event. Shutdown allows 500 ms total for hook queues, then cancels work.
- `g.data.get(key)`, `g.data.list()`, `g.data.update(key,value)` store shared JSON. Nil deletes. Prefix keys to avoid collisions. This is not private storage.
- `g.session.get([id])`, `g.session.list({all=true})`, `g.session.update({id=...,title=...,provider=...,model=...,effort=...})`. By default use the calling session and its CWD. No message history API. Provider, model and effort changes take effect next turn.
- `g.provider.create({name=...,protocol=...,url=...,key=...})`, `update(table)`, `delete(name)`, `list()`. `local models, errors = g.models()` queries providers in parallel without caching. Pass a provider name to restrict it.
- `local text, usage = g.llm({prompt='...',system='...',images={},provider='...',model='...',effort='none'})`. No tools, conversation history or `messages`. Omit model settings to inherit from the session. Catch errors with `pcall`.
## Commands and the client module

```lua
local g,client=require('gior'),require('client')
g.command(function()
  local n=client.pick('Choose source',{'Clipboard note','Draft'})
  if not n then return end
  local text=client.ask('Enter **text**')
  if text==nil then return end
  client.append_input(text,{highlight=true,name='note'})
  client.render('Inserted **note**')
end,{ns='notes',name='insert',desc='Insert a note'})
```

All three fields are required. Last registration wins per `(ns,name)`. TUI spells this `/notes:insert` or `/name` for `__builtin`. Native `/new`, `/resume`, `/stop`, `/quit`, `/reload` take priority. `/connect`, `/model` and `/effort` are built-in Lua commands. `g.commands()` returns entries with ns, name, desc and run. `entry.run()` calls directly with no arguments in the current coroutine and session (not a new queue entry).

All clients implement `require('client')`. Calls work in any context, including init and hooks. Interactive requests wait in FIFO order independently of the runtime command queue. Pick returns a one-based index into a string list. Ask accepts a Markdown title and returns a string including possible empty input. Escape returns nil. Render writes transient Markdown, never history or model context. `append_input(text[,opts])` inserts without sending. Highlighted chunks display as atomic `@name` labels, including on replay. The actual message, including model input, contains U+FFF9, name, U+FFFA, text, U+FFFB with reserved characters escaped. Labels are not redaction.

Other client helpers: `read`, `write`, `append`, `edit`, `remove`, `ls`, `glob`, `grep`, `sh`, `json_encode`, `json_decode`, `send_image` (registered as `view` in the REPL). `excluded(name)` controls built-in registration, not permissions.

## Providers

```lua
local g=require('gior')
g.provider.create{
  name='custom', protocol='chat', url='https://api.example.com/v1',
  key=os.getenv('EXAMPLE_KEY'),
  headers={['HTTP-Referer']='https://gior.dev',['X-Title']='Gior'},
  models={
    ['gpt-5']={name='GPT-5',context=400000,
      price={input=1.25,output=10,cache_read=0.125,cache_write=1.25}},
    ['custom-model']={},
  }, discover=true,
}
```

Protocols: `chat`, `responses`, `messages`. Headers apply to all requests. `update` retains omitted fields and replaces explicit model/header maps; changing URL clears omitted credentials and headers. `list` omits both keys and headers. Discovery defaults to true; false uses only configured models. Static metadata wins on duplicate IDs and remains available alongside discovery errors. `g.models([name])` returns entries with provider, id, name (defaults to id), optional context in tokens and price in USD per million tokens. Missing prices are unknown.
