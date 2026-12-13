# Gior

A small AI harness with one model tool: a persistent Lua 5.4 REPL. The Go library owns the agent loop, provider streams and SQLite history. The terminal client and JSON-RPC server use the same public API. Plugins are editable Lua files.

## Build and install

Requires Go 1.24.2 or later, a C compiler, `pkg-config` and the Lua 5.4 headers and static library. On macOS install the Xcode command line tools and `brew install lua@5.4 pkgconf`. On Debian/Ubuntu install `build-essential pkg-config liblua5.4-dev` and a current Go toolchain.

```sh
make install
export PATH="$HOME/.local/bin:$PATH"
gior
```

`make build` produces `bin/gior` with Lua linked statically. Both `make install` and the release installer install only `~/.local/bin/gior` (override with `PREFIX` or `BIN_DIR`). Neither touches `~/.gior`.

From a local checkout, `make plugins-update` replaces only installed plugin directories whose names match directories in the repository’s `plugins/`. Local edits inside matching plugins are overwritten. It skips symlinks, leaves other plugins untouched and never installs new ones.

`make plugins-override` replaces the entire `~/.gior/plugins` directory with the repository's `plugins/`, **deleting local edits and extra plugins**. It respects `GIOR_HOME` and leaves `init.lua` and other data alone.

**Trust boundary:** Lua and plugins run with your account's permissions, including filesystem, shell, network and environment access. There is no sandbox or approval prompt. Run in an isolated environment if you do not trust the model, plugins or workspace. Session history and tool output are stored locally in plain text.

## First conversation

Run `/connect`, select `+ new provider`, then enter a name, protocol, base URL and optional literal API key. The key is masked in the form but stored in plain text in the local SQLite database. No environment lookup or interpolation is performed. Select an existing entry to edit or delete it; `/connect NAME` switches providers directly.

`/model` requests the model list; use `/model ID` to select one directly. Base URLs include any version prefix. The protocols `chat`, `responses` and `messages` append `/chat/completions`, `/responses` and `/messages`, respectively. Omit the key for a local server without authentication. Only set `/effort` if your model supports it.

Press Enter to send, Shift+Enter (on compatible terminals) or Alt+Enter for a newline, Esc to stop a turn. Sending while busy queues a steering message for the next model request. The input stays visible with `steering...` until accepted. Rejected text and newer drafts are preserved. Type `/` to filter commands, use arrows to navigate and Enter to run the selection. Unmatched slash text is sent as a prompt. `/resume` shows saved sessions; `/resume ID` restores history, not VM globals. `/new` starts fresh. Run `gior -resume ID` to resume directly.

## Embed the agent

Import `github.com/ethanhamilthon/gior/giorlib`. In a process with an existing provider saved under `home`:

```go
func ask(ctx context.Context, home, provider, model, text string) error {
    agent, events, err := giorlib.Start(ctx, giorlib.Options{
        Home: home, Provider: provider, Model: model,
    })
    if err != nil { return err }
    defer agent.Close()
    if err := agent.Prompt(ctx, text); err != nil { return err }
    for event := range events {
        switch event.Kind {
        case "text.delta": fmt.Print(event.Text)
        case "error": return errors.New(event.Text)
        case "turn.finished": return nil
        }
    }
    return ctx.Err()
}
```

One `Start` owns one session. Drain its ordered event channel continuously. `Prompt` returns on queueing, `input.accepted` confirms persistence, `input.rejected` reports a discarded steer. `Stop` requests cancellation without closing the session. `Close` releases resources and closes the stream. Use `Info`, `Update` and `Mentions` for session operations. Use `ListSessions`, `GetSession`, `ListProviders`, `SaveProvider`, `DeleteProvider`, `Models` and `ListPlugins` without starting an agent. Do not open the same saved session in multiple writers.

The activity row starts with `thinking...`, keeps the latest helper visible until another helper or streamed reply (`writing...`) replaces it, and shows line counts only after `edit` or `write` changes a file: `✳ 16 sec · +100/-1 · read: main.go`. The final timer retains the counts: `✓ 21 sec · +100/-1`. Counts accumulate per operation (not a Git diff). Shell changes are not tracked. Statistics skip binary or large files (>4 MiB or >250,000 combined newlines) and approximate large rewrites. The footer rounds abbreviated token counts to one decimal place (`↑635,4K ↓12,2K C48%/99% CTX32,1K`). Cache percentages show the session rate (only requests reporting cache data) followed by the last request rate. `—` means unavailable.

## Lua

Two separate Lua states live for the session: the model REPL and the plugin host. Globals persist between calls, not across `Start` calls. Use `print(docs())` for the built-in reference. The model can call `read`, `write`, `edit`, `grep`, `sh`, `view` and `docs`. Helpers resolve paths against the session working directory; native Lua file calls use the process working directory. `Stop` interrupts normal Lua loops and helper shell process groups, not arbitrary blocking native Lua calls.

**Migration:** `gior` is no longer global. Add `local gior = require("gior")` to each custom startup script or plugin using it.

The default `~/.gior/init.lua` loads `plugins/*/init.lua` in name order. For example, create `~/.gior/plugins/example/init.lua`:

```lua
local gior = require("gior")
gior.system('Use double(n) to double a number.')
gior.repl_function('double', function(n) return n * 2 end)
gior.on('turn.finished', function(event) gior.log(event.text) end)
```

`gior.home`, `gior.session()` and `gior.mentions(fn)` provide home, current session data and extra mentions. Plugin errors go to `gior.log`. See `plugins/local` (project instructions), `plugins/skills` (skill discovery), `plugins/herdr` (pane status) and `plugins/rex` (Rex program status).

Inside Rex (`REX_BLOCK` set), the Rex plugin reports the session title and working/idle state via OSC 7501 and clears the record on exit. It writes to `/dev/tty` without changing the block label.

## JSON-RPC

Run `gior --rpc`. Exchange one JSON-RPC 2.0 object per line on stdin/stdout. Keep stdin open during a turn. Replies have an `id`; `event` notifications may interleave. Pass flat named parameters matching the Go fields. Set the home with `GIOR_HOME` or `-home`.

```jsonl
{"jsonrpc":"2.0","id":1,"method":"listProviders"}
{"jsonrpc":"2.0","id":2,"method":"start","params":{"provider":"openai","model":"gpt-4.1"}}
{"jsonrpc":"2.0","id":3,"method":"prompt","params":{"text":"What is in this directory?"}}
```

Offline methods: `listSessions`, `getSession`, `listProviders`, `saveProvider`, `deleteProvider`, `models`, `listPlugins`. Runtime methods: `start`, `info`, `update`, `mentions`, `prompt`, `stop`, `close`. Close before starting a different session.

## Development

`make test` runs race-enabled tests using temporary homes and local HTTP fixtures, without API keys. `make lint` runs `go vet`; `make loc` counts Go (including tests), Lua and C (including headers) lines by directory. For direct Go commands on macOS set `PKG_CONFIG_PATH="$(brew --prefix lua@5.4)/lib/pkgconfig"` in the environment. The public library lives in `giorlib`, the native bridge in `giorlib/internal/lua`, and both clients in `giorclient`.
## Reference and releases

- [Go and JSON-RPC](docs/api.md) · [Lua and plugins](docs/lua.md) · [Audit and benchmarks](docs/audit.md)
- `/connect`, `/model` and `/resume` open searchable pickers. Pickers show up to six entries. Type `@` at a word boundary to browse one directory at a time, including hidden and Git-ignored entries. Plugin paths appear last. Tab opens a directory; Backspace with an empty filter goes up one level. Enter inserts a mention; Esc cancels. The composer grows with newlines and wraps long lines. Use ↑/↓ to move between rows and Ctrl+P/N for history. The draft, sent messages and assistant Markdown wrap by word. Completed Markdown blocks go straight into native scrollback without partial previews. Resumed answers use the same renderer.
- Mentions show an accented `@filename`, `@directory/` or `@plugin-label`. Left, Right, Backspace and Delete treat each as one unit. Local history keeps mentions; typed or pasted `@text` stays literal. Sending expands mentions to `@/absolute/path` or `@"/path with spaces"` in the prompt, not binary attachments.
- `Ctrl+V` pastes text. On macOS it checks for a clipboard image first and inserts `@image-1.png`, `@image-2.png`, etc. Files stay in a private `/var/tmp/gior-*` directory after sending and exiting. Remove them when no longer needed; the OS may clear temporary files. `Cmd+V` and the Cyrillic equivalents work when the terminal forwards the keys. If it intercepts Paste, map the shortcut to send `Ctrl+V` (hex `16`). Terminal text paste remains literal.
- `make package` creates an archive and SHA-256 manifest under `dist/`. Verify with `shasum -a 256 -c <archive>.sha256`, extract, then run `sh install.sh` inside the extracted folder. The installer requires no Go or Lua build tools.
