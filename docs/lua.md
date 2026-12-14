# Lua 5.4

`GIOR_HOME/init.lua` selects plugins. The default runs each `plugins/<name>/init.lua` once per Start, in sorted order. Without the startup file the same list loads automatically. Plugin code shares a VM, separate from the model. Ordinary plugin errors go to `gior.log`. Both states have native Lua standard libraries. They are not sandboxes. Avoid blocking native operations, process exit, changing hooks or writing to stdout directly; they can block cancellation, terminate the process or corrupt RPC. Built-in `sh` supports cancellation. Relative helper paths use the session directory, unlike `io.open`.

## Plugin interface

Import modules in each file that uses them. Neither is a global or registered in the model REPL.

```lua
local gior = require("gior")
local client = require("client")
```

On every Start the plugin VM registers `gior`, then `client` (empty by default), then executes the client's optional `Options.Lua` source before user startup and plugins. For optional client features check `if client.notify then ... end`. Only explicitly registered REPL functions expose plugin functionality to the model.

- `gior.home`, `gior.plugins`, `gior.load(name)` — home, discovered names and entry loader.
- `gior.log(text)`, `gior.session()` — log or get the latest session fields (`id`, `title`, `cwd`, `provider`, `model`, `effort`, `busy`). Nil after close.
- `gior.system(text)` — append a system section at startup.
- `gior.on(kind, fn)` — receive lifecycle and tool notifications in order, excluding text and reasoning deltas. The argument contains `kind`, `session_id`, `turn_id`, `text`. Keep callbacks short.
- `gior.mentions(function() return {label='/path'} end)` — additional mentions. The key is the display label; the TUI resolves relative paths against the session working directory and sends absolute paths.
- `gior.fn(name, fn)` — register at startup. Called from the other VM with copied values; return one value. Use nil, strings, booleans, numbers, string-keyed maps or dense 1-based arrays. Cycles, userdata, mixed tables and nesting beyond 32 are unsupported. Empty tables convert as maps.
- `gior.builtin.*` — copies of the model REPL built-ins (`read`, `write`, `append`, `remove`, `edit`, `ls`, `glob`, `grep`, `sh`, `encode_json`, `decode_json`, `docs`) running in the plugin VM, e.g. `gior.builtin.read('README.md')`. They do not access the model REPL state and ignore `gior.wrap` middleware. Relative paths use the session directory.

## Plugin events

```lua
local gior = require('gior')
gior.on('prompt', function(ev)
  gior.log('Persisted '..#ev.text..' bytes for turn '..ev.turn_id)
end)
```

`prompt` fires once per persisted user message, including steering, with the original `text`, `session_id` and `turn_id`. Rejected input, failed writes and history replay never fire it. `input.accepted` and `input.rejected` are client acknowledgements only, not Lua hooks.

Loading, registration and the REPL snapshot finish synchronously. Register hooks, exports, middleware, sources, documentation and system sections during startup only. To build topics from finalized plugin status, register `gior.snapshot_docs(function(status) ... end)` during loading and call `gior.docs` inside it. `startup.finished` is too late for registration. It is queued first, before `app.started` and `session.started`.

Notifications run asynchronously in one FIFO per plugin VM, across turns. Handlers run in registration order; errors are logged and nested events join the tail. `ev.session` captures emission-time fields; `gior.session()` reads current state and returns nil after close. Turn cancellation does not cancel hooks. A slow hook can grow the in-memory queue and delay synchronous mentions or exported REPL calls, which share the VM.

Shutdown queues `session.closed` then `app.quit`. Close waits for quit and all earlier work together for at most one second. On timeout the host logs, cancels interruptible work and discards pending notifications. Quit is then best effort; a blocked native call can delay VM cleanup beyond Close.

## Direct completion (plugin VM only)

```lua
local gior = require('gior')
local answer = gior.llm('What is the capital of France?')
for _, p in ipairs(gior.providers()) do
  if p.name == 'local' then
    answer = gior.llm('Hello', {provider=p.name, model='qwen3:8b',
      system='Translate into Japanese.', effort='none'})
  end
end
```

`gior.providers()` reads the host's current configuration each time. It returns an array sorted by name, with only `name`, `protocol`, `url`. No credentials or network discovery.

`gior.llm(prompt[, opts])` takes a string and optional string fields as shown above. It returns one string; catch errors with `pcall`. Each call defaults to the latest session provider, model and effort. Switching providers requires a model. Any explicit model drops inherited effort. Explicit effort wins (`none` disables it). Only the supplied system string and prompt are sent. No session changes, history, tools, events, retries or session usage charges; provider billing still applies.

Calls are synchronous and block the shared plugin VM. Avoid long requests in lifecycle callbacks. The model REPL gets neither binding unless you explicitly expose a wrapper via `gior.fn`.

## REPL middleware

During startup call `gior.wrap(name, function(next, ...) ... end)` for a built-in (`read`, `write`, `append`, `remove`, `edit`, `ls`, `glob`, `encode_json`, `decode_json`, `sh`, `grep`, `view`, `docs`, `print`, `io.write`) or an earlier `gior.fn`. Unknown names raise an error. The newest wrapper runs first. Pass arguments explicitly to `next`, change the return value, skip `next`, or raise an error. A later registration under the same name replaces the chain.

```lua
local gior = require("gior")
gior.wrap("read", function(next, path, ...)
  gior.log("read: " .. path)
  return next(path, ...)
end)
```

Wrappers run in the plugin VM with the same one-result bridge as plugin functions. `print` arguments are formatted in the REPL before crossing the bridge. A call to `edit` counts as one operation, not additional calls to `read` and `write`. Wrappers observe helper calls, not arbitrary Lua or shell I/O; they are not a sandbox. The terminal uses `client.info` internally to track activity. Other clients need not supply it.

Plugins may call original built-ins directly through `require('gior').builtin` (without applying wrappers), e.g. `gior.builtin.read(path)`.

## Model tool

The tool schema accepts `{"code":"print(docs())"}`. Variables assigned without `local` persist in this active session. Return values do not print. Normal syntax/runtime errors produce a tool result; the next invocation can keep using existing globals.

```lua
print(docs('grep'))
print(read('README.md', 1, 10))
print(grep('func Start', {path='giorlib', glob='*.go', context=2}))
local result = sh('go version', {timeout=10})
print(result.code, result.out, result.err)
```

`write(path, text)` overwrites and creates parents. `edit(path, old, new, count)` uses literal matching and requires exactly one match by default; zero replaces all. Both are silent. `view(path)` attaches a local image to the model result, not to terminal output. It rejects files over 2 MiB or images wider or taller than 2800 px without resizing them. Never pass credentials or confidential files to a provider unintentionally.
Prefer Lua helpers for repository work. Use `sh` for Git, builds, tests, external programs and operations the helpers cannot express. Paths are relative to the session directory unless absolute.

- `ls(path='.')` returns sorted entry names including dotfiles. Directories end in `/`.
- `glob(pattern)` matches working-directory relative file paths (`*`, `?`, character classes, `**` for zero or more directories) and returns a sorted array. `glob` and `grep` skip `.git` directories and symlinks, not `.gitignore` matches.
- `append(path, text)` creates missing parents and file, appending exactly the supplied bytes. `remove(path)` deletes just one file, symlink or empty directory. Neither prints output.
- `grep(pattern, opts)` searches lines with a Go regexp, returning `path:line:text` lines. `path` accepts a file, directory or ordered list (default `.`). Overlapping roots do not duplicate files. `glob` accepts one pattern or alternatives; patterns without `/` match basenames, others match relative to each root. `ignore_case=true` enables case folding. `before` and `after` override `context` independently. `files_only=true` returns an array of matching paths instead. `limit` defaults to 200 matches (or files) across all roots.
- `encode_json(value)` returns JSON text. `decode_json(text)` returns Lua values. JSON null is the sentinel `decode_json('null')`, not `nil`. Empty Lua tables encode as objects; use `decode_json('[]')` for an empty array. Decoded integers must fit signed 64 bits. Cyclic, sparse or mixed-key tables raise errors.

```lua
local files = grep('TODO', {path={'giorlib','giorclient'}, glob={'*.go','*.lua'}, files_only=true})
print(encode_json(files))
```
### Session settings

From a plugin callback, `gior.update({title='Investigate timeouts'})` persists one patch. Nonempty string fields: `provider`, `model`, `effort`, `title`. Changing provider resets omitted model and effort. Only title can change while busy. Add `if_title=ev.session.title` to skip a delayed patch if the title has since changed. Use `pcall` for errors. `gior.session()` reflects committed changes; `resumed` at `session.started` distinguishes restored sessions.

`gior.on('update.*', function(e) gior.log(e.kind..': '..e.old..' -> '..e.new) end)` receives each changed field in provider/model/effort/title order, after exact listeners like `update.title`. `e.session_id` identifies the session and `e.automatic` indicates first-input fallback. Nested notifications run after already queued events. One `session.updated` follows a changed patch. The official autorename plugin uses a separate tool-free completion on the first `prompt` and keeps the fallback on failure; skip loading it to avoid that additional request.
### Plugin documentation

Register `gior.docs('memory', 'Use memory.search(query) to find saved notes.')` during startup. Both arguments must be nonblank strings; duplicate and built-in topics raise errors. The `startup.finished` hook receives `event.status` keyed by installed plugin name (`loaded`, `skipped`, `failed`). At the end of startup a session-local snapshot crosses into the REPL. `print(docs())` includes a sorted topic index and `print(docs('memory'))` retrieves the text. Topics do not enter the model prompt automatically. The core (`giorlib/self.lua`) always supplies the identity system section and the `gior`, `config`, `plugin-api` and `plugins` topics before any startup code runs, so plugins cannot register those names; TUI clients add `commands`.
