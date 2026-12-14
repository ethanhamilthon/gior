# Gior — AI Harness Engine

Gior is an open-source, low-level AI harness for coding. A single binary handles the agent loop, storage, provider integration and tool execution. Lua plugins give you full control over the context, features, agent workflow and UI. Gior is not another Claude Code or Codex. It is a tool for building the harness that fits the way you work.

Many current models work better with a small harness. Gior gives them that minimum: one tool, a persistent Lua 5.4 REPL. You configure the rest yourself.

## Quick start

1. Install the latest release (macOS or Linux, arm64 or amd64):

   ```sh
   curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/gior/main/scripts/get.sh | sh
   ```

   The [script](scripts/get.sh) downloads the archive for your platform from [GitHub Releases](https://github.com/ethanhamilthon/gior/releases), verifies its SHA-256 checksum and installs `~/.local/bin/gior`. If `~/.gior/plugins` does not exist yet, it also copies the official plugins there; existing plugins are never touched. Make sure `~/.local/bin` is in your `PATH` and run `gior -version` to check.

   Options (environment variables): `GIOR_VERSION=0.0.1` pins a version, `PREFIX` or `BIN_DIR` change the install location, `GIOR_HOME` changes the Gior home.

2. Run `gior`, connect a provider with `/connect` and start coding.

### Manual install

Download `gior-<version>-<os>-<arch>.tar.gz` and its `.sha256` file from the [latest release](https://github.com/ethanhamilthon/gior/releases/latest) (`darwin-arm64`, `darwin-amd64`, `linux-amd64` or `linux-arm64`), then verify, extract and install it:

```sh
shasum -a 256 -c gior-0.0.1-darwin-arm64.tar.gz.sha256
tar xzf gior-0.0.1-darwin-arm64.tar.gz
cd gior-0.0.1-darwin-arm64
sh install.sh
mkdir -p ~/.gior && cp -R plugins ~/.gior/   # optional: official plugins
```

## Plugins and Lua

Gior has a small core. Everything else lives in plugins. A plugin is a plain Lua file, `~/.gior/plugins/<name>/init.lua`. The default `~/.gior/init.lua` loads every plugin in name order. Plugins can:

- add text to the system prompt (`gior.system`);
- give the model new REPL functions (`gior.fn`);
- use the model's built-in helpers themselves (`gior.builtin.read(path)`, `gior.builtin.sh(cmd)`, ...);
- react to agent events such as `session.started`, `prompt` or `turn.finished` (`gior.on`);
- add entries to the `@` mention picker (`gior.mentions`);
- publish documentation the model can read with `docs()` (`gior.docs`);
- call a model themselves (`gior.llm`).

```lua
-- ~/.gior/plugins/example/init.lua
local gior = require("gior")
gior.system('Use double(n) to double a number.')
gior.fn('double', function(n) return n * 2 end)
gior.on('turn.finished', function(event) gior.log(event.text) end)
```

Each session has two separate Lua 5.4 states: the model's REPL and the plugin host. REPL globals persist between tool calls in a session but not across sessions. The model works through helpers: `read`, `write`, `edit`, `grep`, `ls`, `glob`, `sh`, `view` and `docs`. Helpers resolve paths against the session working directory; native Lua file calls use the process working directory. `Stop` interrupts normal Lua loops and helper shell process groups, not arbitrary blocking native Lua calls. `gior.home`, `gior.session()` and `gior.mentions(fn)` provide the home directory, current session data and extra mentions. Plugin errors go to `gior.log`.

The core always tells the model what Gior is and documents the installation, config, plugin API and plugin status (`docs('gior')`, `docs('config')`, `docs('plugin-api')`, `docs('plugins')`), so the agent can inspect and improve itself without any plugin. These topics live in [`giorlib/self.lua`](giorlib/self.lua).

Official plugins in [`plugins/`](plugins):

| Plugin | What it does |
| --- | --- |
| `local` | Adds `AGENTS.md` from the working directory to the system prompt. |
| `skills` | Discovers `~/.agents/skills/*/SKILL.md` and lists skills in the prompt and `@` picker. |
| `autorename` | Generates a short session title from the first request. |
| `herdr` | Reports session state to Herdr when running inside a Herdr pane. |
| `rex` | Reports the session title and working/idle state to Rex via OSC 7501. |

From a source checkout, `make plugins-update` refreshes installed plugins that match the repository's `plugins/` (local edits in those plugins are overwritten). `make plugins-override` replaces the entire `~/.gior/plugins` directory, **deleting local edits and extra plugins**. Both respect `GIOR_HOME`. See [Lua and plugins](docs/lua.md) for the full reference.

The agent REPL has no `os`, `io`, `debug`, `package`, `require`, `load`, `loadfile` or `dofile`. Use `print` for text output. `--exclude sh,write,append,remove` disables named REPL helpers (repeatable; disabling `read` or `write` also disables `edit`). `--no-plugins` skips user `init.lua` and plugin loading. In Go use `Options.ExcludeBuiltins` and `Options.NoPlugins`. Trusted client bootstrap and core code still run in the separate plugin VM.

**Trust boundary:** Enabled helpers (including `sh`) and plugins run with your account's permissions, including filesystem, shell, network and environment access. There is no sandbox or approval prompt. Run in an isolated environment if you do not trust the model, plugins or workspace. Session history and tool output are stored locally in plain text.

## Build from source

Requires Go 1.24.2 or later, a C compiler, `pkg-config` and the Lua 5.4 headers and static library. On macOS install the Xcode command line tools and `brew install lua@5.4 pkgconf`. On Debian/Ubuntu install `build-essential pkg-config liblua5.4-dev` and a current Go toolchain.

```sh
make install
export PATH="$HOME/.local/bin:$PATH"
gior
```

`make build` produces `bin/gior` with Lua linked statically. Both `make install` and the release installer install only `~/.local/bin/gior` (override with `PREFIX` or `BIN_DIR`). Neither touches `~/.gior`; only `scripts/get.sh` copies the official plugins when `~/.gior/plugins` is missing.

## First conversation

Run `/connect`, select `+ new provider`, then enter a name, protocol, base URL and optional literal API key. The key is masked in the form but stored in plain text in the local SQLite database. No environment lookup or interpolation is performed. Select an existing entry to edit or delete it; `/connect NAME` switches providers directly.

`/model` fetches models from all configured providers in parallel. Picking a row selects both the provider and model. `/model ID` uses the current provider. Base URLs include any version prefix. The protocols `chat`, `responses` and `messages` append `/chat/completions`, `/responses` and `/messages`, respectively. Omit the key for a local server without authentication. Only set `/effort` if your model supports it.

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

## JSON-RPC

Run `gior --rpc`. Exchange one JSON-RPC 2.0 object per line on stdin/stdout. Keep stdin open during a turn. Replies have an `id`; `event` notifications may interleave. Pass flat named parameters matching the Go fields. Set the home with `GIOR_HOME` or `-home`.

```jsonl
{"jsonrpc":"2.0","id":1,"method":"listProviders"}
{"jsonrpc":"2.0","id":2,"method":"start","params":{"provider":"openai","model":"gpt-4.1"}}
{"jsonrpc":"2.0","id":3,"method":"prompt","params":{"text":"What is in this directory?"}}
```

Offline methods: `listSessions`, `getSession`, `listProviders`, `saveProvider`, `deleteProvider`, `models`, `listPlugins`. Runtime methods: `start`, `info`, `update`, `mentions`, `prompt`, `stop`, `close`. Close before starting a different session.

## Development

The version lives in the `VERSION` file. Every push to `main` runs the checks and builds archives on Linux and macOS for arm64 and amd64; when `VERSION` names a version without a release yet, CI publishes `v<VERSION>` with all four archives, which `scripts/get.sh` installs.
`make test` runs race-enabled tests using temporary homes and local HTTP fixtures, without API keys. `make lint` runs `go vet`; `make loc` counts Go (including tests), Lua and C (including headers) lines by directory. For direct Go commands on macOS set `PKG_CONFIG_PATH="$(brew --prefix lua@5.4)/lib/pkgconfig"` in the environment. The public library lives in `giorlib`, the native bridge in `giorlib/internal/lua`, and both clients in `giorclient`.
## Reference and releases

- [Go and JSON-RPC](docs/api.md) · [Lua and plugins](docs/lua.md) · [Audit and benchmarks](docs/audit.md)
- `/connect`, `/model` and `/resume` open searchable pickers. Pickers show up to six entries. Type `@` at a word boundary to browse one directory at a time, including hidden and Git-ignored entries. Plugin paths appear last. Tab opens a directory; Backspace with an empty filter goes up one level. Enter inserts a mention; Esc cancels. The composer grows with newlines and wraps long lines. Use ↑/↓ to move between rows and Ctrl+P/N for history. The draft, sent messages and assistant Markdown wrap by word. Completed Markdown blocks go straight into native scrollback without partial previews. Resumed answers use the same renderer.
- Mentions show an accented `@filename`, `@directory/` or `@plugin-label`. Left, Right, Backspace and Delete treat each as one unit. Local history keeps mentions; typed or pasted `@text` stays literal. Sending expands mentions to `@/absolute/path` or `@"/path with spaces"` in the prompt, not binary attachments.
- `Ctrl+V` pastes text. On macOS it checks for a clipboard image first and inserts `@image-1.png`, `@image-2.png`, etc. Files stay in a private `/var/tmp/gior-*` directory after sending and exiting. Remove them when no longer needed; the OS may clear temporary files. `Cmd+V` and the Cyrillic equivalents work when the terminal forwards the keys. If it intercepts Paste, map the shortcut to send `Ctrl+V` (hex `16`). Terminal text paste remains literal.
- `make package` creates `dist/gior-<version>-<os>-<arch>.tar.gz` and a SHA-256 manifest. Verify with `shasum -a 256 -c <archive>.sha256`, extract, then run `sh install.sh` inside the extracted folder. The installer requires no Go or Lua build tools.
