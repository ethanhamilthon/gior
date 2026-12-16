return function(topics)
local helpers={}
for name,desc in pairs(topics) do
    helpers[#helpers+1]='- '..(name=='view' and desc:gsub('^view','send_image') or desc)
end
table.sort(helpers)
require('client').skill{
    name='plugins',
    desc='Read before changing agent behavior or answering plugin questions: discovery, scope, complete gior/client Lua APIs, examples and verification.',
    body=[=[
# Authoring and troubleshooting Gior packages
## Find the right change
- Clarify scope if ambiguous: this request only, a persistent project rule, or all projects? For one reply, do not install anything. For persistent changes inspect existing instructions, helpers, commands and skills first. Prefer extending the owning package to overriding it. Do not assume AGENTS.md is read; look for a loader.
- Project: .gior/plugins/<name>/init.lua under the exact working directory. Global: <home>/plugins/<name>/init.lua. Resolve --home first, then GIOR_HOME, then ~/.gior. If needed and available, print(sh('printf "%s" "${GIOR_HOME:-$HOME/.gior}"').out) for the environment default, not a CLI override. Use absolute paths, not literal ~, in file helpers. No ancestor search. Discovery expects real directories with a regular init.lua. If the roots coincide they load once.
- In the REPL try print(table.concat(glob('.gior/plugins/*/init.lua'),'\n')). Use ls on the global plugins directory and read the relevant init.lua and modules. Check names, exports and dependencies, not just filenames. Search Lua files for instruction, skill, fn, command and on registrations. RPC listPlugins reports successful user package names. There is no g.plugins(), package marketplace API or automatic dependency installer. For upstream examples inspect giorclient/client/init.lua and commands/*.lua in the Gior repository. Review third-party code and provenance before installing it.
- TUI remembers project trust by canonical directory; ACP and RPC load local packages without asking. --no-plugins skips global and project plugins. These are trusted programs with OS access. Never run unreviewed code to inspect it, expose credentials, or silently broaden scope.
- Choose g.instruction for short always-on rules, client.skill for long guidance read on demand, g.fn for model-callable operations, g.command for explicit user actions, g.on for observations. Hooks cannot intercept, rewrite or veto prompts. A skill description should say WHEN to read it. A skill is not enforcement. Prefer narrow functions with validated arguments and explicit effects.

## Layout and execution
One Runtime has two Lua VMs. Trusted packages share one VM with per-package globals and module caches. The restricted agent REPL uses the other, with one environment per session. Host calls suspend their coroutine; other sessions can run. Pure Lua loops or blocking native calls can stall a VM. Standard libraries including debug are available to packages; these environments are not security sandboxes.

`require` looks up `gior` and `client`, private modules (e.g. `util.format` from `util/format.lua` or `util/format/init.lua`), then exports of already loaded packages. Return a table from `init.lua` to expose functions via `require('plugin-git').diff()`. Shared objects are passed by reference. Built-ins (`__builtin-`) load before global plugins (`plugin-`), then project plugins (`local-`). Do not depend on order within a level. Use `/reload` or RPC `reload` to unload and load again.

```lua
local g = require('gior')
g.fn('double', function(n) return n*2 end)
g.instruction('arithmetic', 'double(n) returns twice n.')
require('client').skill({name='example',desc='Example workflow',body='Use print(double(21)).'})
g.on('turn.finished', function(e)
  g.data.update('example:last', {id=e.session_id, status=e.text})
end)
```

Registrations are init-only. `fn`, `instruction` and `skill` use last registration wins. Instructions preserve first position; pass nil to remove, or a function evaluated for each turn. The system prompt is instructions followed by skill names and descriptions. `fn` adds no automatic documentation. The session REPL has `print`, `skill(name)` and registered functions, but no package, require, io, os, debug or source loaders. REPL globals survive turns and reloads in one runtime only. After state loss a user-role reset notice precedes the next input.

- `g.on(name, fn)` is asynchronous, not middleware. Hooks are ordered per package. Examples: `session.created`, `session.updated`, `turn.started`, `prompt`, `step.started`, `tool.started`, `skill.read` (name in e.text), `note` (counter name in e.text), `tool.finished`, `step.finished`, `turn.error`, `turn.cancelled`, `turn.finished`, `app.quit`. Also `error` on failure. No token deltas. `e.kind`, `e.text`, `e.session`, `e.session_id`, `e.turn_id` describe the event. Shutdown allows 500 ms total for hook queues, then cancels work.
- `g.data.get(key)`, `g.data.list()` (keys only), `g.data.update(key,value)` store shared JSON. Nil deletes. Prefix keys to avoid collisions. This is not private storage.
- `g.session.get([id])`, `g.session.list({all=true})`, `g.session.update({id=...,title=...,provider=...,model=...,effort=...})`. By default use the calling session and its CWD. No message history API. Provider, model and effort changes take effect next turn.
- `g.provider.create({name=...,protocol=...,url=...,key=...})`, `update(table)`, `delete(name)`, `list()`. `local models, errors = g.models()` queries providers in parallel without caching. Pass a provider name to restrict it.
- `g.settings({output_size=4096})` sets runtime options and returns the current ones; `g.settings()` only reads. `output_size` caps each Lua tool result in bytes (default 8192); longer output keeps its head and tail with a truncation notice in the middle, and the cap is stated in the tool description. Applies from the next turn; reload resets to defaults, so set it in package init.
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
  client.notify('Inserted note')
end,{ns='notes',name='insert',desc='Insert a note'})
```

All three fields are required. Last registration wins per `(ns,name)`. TUI spells this `/notes:insert` or `/name` for `__builtin`. Native `/new`, `/resume`, `/stop`, `/quit`, `/reload` take priority. `/connect`, `/model` and `/effort` are built-in Lua commands. `g.commands()` returns entries with ns, name, desc and run. `entry.run()` calls directly with no arguments in the current coroutine and session (not a new queue entry).

All clients implement `require('client')`. UI calls can occur even in init and hooks. Interactive requests are serialized independently of the runtime command queue. Pick returns a one-based index into a string list. Ask accepts a Markdown title and returns a string including possible empty input. Cancellation returns nil (Escape in TUI). Notify displays a plain `-- text` line; render displays Markdown. Neither writes to history or model context. `client.pin("md", text)` or `client.pin("diff", text)` replaces a transient panel without adding to history. TUI shows up to six rows (↑/↓ scroll, Esc closes); RPC forwards the notification; ACP ignores it. `append_input(text[,opts])` inserts without sending. In TUI highlighted chunks display as atomic `@name` labels, including on replay. The actual message, including model input, contains U+FFF9, name, U+FFFA, text, U+FFFB with reserved characters escaped. Labels are not redaction. RPC forwards UI operations to the host. In ACP, render and notify use a session message when a session is available, ask and pick return nil and append_input is unavailable.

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

## API details and edge cases
Here g = require('gior') and client = require('client') in package Lua, NOT the model REPL. There is no g.call or require('tui'/'rpc'/'acp') transport API. Do not paste package code into the REPL. Register synchronously from init.lua or modules it requires during initialization. Put pure helpers in separate files. Do not supply both a.lua and a/init.lua. A nil module return becomes true. Avoid cycles, mutating other exports and relying on a later package. Namespace registrations and storage keys; only deliberately replace identity, cwd or tools. Failed init discards registrations, not external side effects.

- g.fn(name,fn) exposes a function by global REPL name. Use a Lua identifier, e.g. notes_find. Document arguments, returns and errors in an instruction. Use JSON-like values crossing the host boundary, not closures or metatables. g.instruction(name,fn) calls fn with no arguments: return a string, keep it fast, read-only and safe for model context. client.skill{name=...,desc=...,body=...} needs three strings, not a filename or callback. g.log(message) reports a package-prefixed diagnostic, not a user message. Never log secrets. Package print goes to stderr; keep stdout clean for transports.
- g.session.get() may be nil outside session context, especially init. g.session.get(id) returns id, cwd, provider, model, effort, title, active, created_at, updated_at and usage={input,output,cached}. g.session.list() filters stored sessions by calling CWD; use {all=true} explicitly across directories. g.session.update accepts partial settings and optional if_title: a nonempty expected title guards against overwriting a renamed session. Use a specific id in delayed work. There is no Lua session.create/delete, turn control or transcript reader.
- Hook text depends on kind: prompt is accepted input, tool.started the arguments, tool.finished the result, turn.finished completed/stopped/failed. Not every event has a session. Do not loop on session.updated by unconditionally updating it again. Keep per-session state keyed by ID; mutable module locals are shared among sessions and disappear on reload. Persistent g.data values are profile-wide. Avoid reserved trust: keys. Host calls may yield; a read followed by a write is not an atomic transaction.
- g.provider.list() returns name, protocol, url, models and discover for each provider. Update by name; headers are string pairs. Do not echo keys. g.models([provider]) returns a list and a provider-name-to-error map. Check both. Optional models[id] settings include context (tokens) and price (USD per million tokens: input and output, optional cache_read and cache_write defaulting to input). Preserve other entries when updating models. g.llm returns text plus usage={input,output,cached}; supply explicit provider/model outside sessions. It can incur charges and send data off-machine. Do not call it on every init or turn by default.

## require('client') reference
UI: pick(title,options), ask(title), render(markdown), notify(text), pin(type,text), append_input(text[,opts]) as above. Only ask for interaction on a user-driven path. Guard nil before indexing a choice; handle errors separately from cancellation. See the current mode skill for how the host responds. client.mode() returns tui, rpc or acp. client.note(name) publishes a `note` event (name in e.text) that adds 1 to the named activity counter, e.g. `5 deploy` in the TUI step row; call it from functions the model runs (g.fn), since outside a live tool call it does nothing. Names are 1-32 bytes without spaces. Built-in helpers already note read, grep, glob, ls, view (send_image), write (write/append), edit, remove, bash (sh), spawn and skill. From a g.fn, client.spawn("sh",command,opts) starts a session task and returns its numeric ID. Retrieve the result later with client.wait(id). The operation and spawn must not be excluded. defaults(provider,model) and set_trust(value) are reserved callbacks for built-ins, not plugin APIs.

Files and process: paths are relative to the client's working directory unless absolute. The following are client methods, not globals in package code. Use client.send_image(path) instead of the REPL alias view(path); it requires a live turn. client.excluded(name) reports --exclude for the REPL name, not permission or availability. The list below includes excluded helpers for API reference:
]=]..table.concat(helpers,'\n')..[=[

edit validates the expected number of matches before replacing all; 0 disables the count check. Read before editing. With sh inspect code, err and timeout; never interpolate untrusted text into a command. Prefer file helpers. Use pcall for recoverable host errors, not to silently discard failures.

## Example: project-specific behavior without changing core
Create .gior/plugins/review/init.lua only if this scope is wanted:
```lua
local g = require('gior')
local c = require('client')
g.instruction('review.style', 'When reviewing, lead with findings and cite file:line.')
c.skill{name='review', desc='Read before a code review',
        body='Check affected callers, error paths and regression tests.'}
g.command(function()
  local path = c.ask('Which file should be reviewed?')
  if not path or path == '' then return end
  c.append_input('Review '..path)
end, {ns='review',name='file',desc='Draft a file review request'})
```
The rule applies next turn after loading. The command only stages text. If existing project guidance is loaded from a file, edit that file instead of adding another loader. Avoid injecting unbounded files or untrusted content into system instructions.

## Verify and roll back
Check Lua 5.4 syntax (luac -p per file if available), review the diff and test with a disposable profile and working directory containing only the intended packages. Syntax checks do not exercise require or callbacks. Reload while idle in TUI/RPC; restart ACP. Inspect stderr for skipped packages. Check the next turn's skill list, read the body with print(skill('review')), or exercise the command including cancellation. A slash command is not a REPL function. Rebuilding is unnecessary for user plugins. To disable, move the package outside both discovery roots and reload; renaming its directory alone still loads it. Preserve user files and state.
]=],
}
end
