
# Tuse - A Coding AI Agent Kernel

![Tuse terminal interface showing a coding conversation and Lua tool calls](docs/screenshot.png)

Tuse is like Pi or DeepSeek Harness. Think of it as a core you can build your ideal coding harness on top of. But unlike Pi/DSH, Tuse is written in Rust (super fast and lightweight), and configs are written in high-level Lua (you don't have to maintain a whole codebase, and you can work on your configs yourself, without an agent).

Tuse is minimal, fast, but super extensible. Tuse will become your everyday coding agent: it doesn't chew through many tokens, you'll understand how your agent works, and you can easily add any custom feature in 10 lines of code.

- Rust core, Lua config. Speed and minimalism.
- A beautiful TUI and full-fledged JSON-RPC. You can build your own client if you get bored with the TUI.
- Zero junk in the context. The default system prompt is ~1K tokens. But you can override even that yourself.
- Any provider. We support 4 kinds of API protocols, and you can use subscriptions through our official wrapper plugin for [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI).
- Single Lua tool. The agent writes Lua too. Code mode is on by default, so the agent works even faster and uses fewer tokens.

There's no compaction, no skills/MCP, no subscription support, no GUI, and no subagents out of the box. That's a deliberate decision: these things change very often, and adding them to the core would mean risking stability. BUT many of them have [implementations by the author](https://github.com/ethanhamilthon/tuse-plugins) that you can download as plugins. OR just ask Tuse to write a config that does things your way.

In short, I built Tuse because all the other coding agents tried to decide for me what was right and what wasn't. And the rules of the game in AI change so often that they can't keep up. In Tuse, we leave a lot up to you while giving you the fastest, most efficient, and most convenient core.

## Quickstart

Tuse is still in Alpha and under active development. The API changes often. Star the repo and wait for more stable versions over the next month. BUT if you want to try it right now:

Install on macOS or Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/tuse/main/release/install.sh | sh
tuse
```

The installer verifies the release checksum and installs only the `tuse` binary.

Inside Tuse:

1. Run `/providers connect`, pick one of the four API types (`openai-chat`, `openai-responses`, `anthropic-messages`, `google-gemini`), enter your base URL, enter your API key (or `$ENV_VAR`) in the masked field, and give the profile a name.
2. Run `/models` to select a discovered model and reasoning effort.
3. Send your first message.

And if you want to use your subscription:

1. Install the author's plugin: `/plugins add ethanhamilthon/tuse-plugins/subs`
2. Run `/subs:setup` and then `/subs:login`, and pick the provider you want.
3. Run `/models` and make sure the model you want is there.


## Configuration: make Tuse yours

Tuse runs fine with no config at all. To customize it, create `~/.config/tuse/init.lua` (or point `TUSE_GLOBAL_CONFIG` at a different file). Settings such as `ui` and `systems` go at the top level. Prompts, functions, hooks, and commands live under a namespace.

```lua
local t = require("tuse")

return {
  systems = { rules = "This is a Rust workspace. Run `cargo test` before finishing." },
  ui = { input = "boxed", picker = "bottom", theme = { accent = "#FFB86C" } },
  work = {
    functions = {
      status = function()
        return t.sh("git status --short").out
      end,
    },
    hook = {
      agent_message = function(e)
        if e.status == "finished" then
          t.sh("printf '\\a'")
        end
      end,
    },
    commands = {
      review = function()
        t.session.set { input = "Review the current diff for bugs and missing tests." }
      end,
      diff = function()
        t.ui.show("diff", "```diff\n" .. t.sh("git diff --stat; git diff | head -200").out .. "\n```")
      end,
    },
  },
}
```

Edit your config and run `/reload` (or ask Tuse to edit it and call `reload()`) to apply changes live.

## System prompt and reusable instructions

`systems` supports two forms:

- **Replace everything** with a single string:

```lua
return {
  systems = "You are Tuse, a coding agent.",
}
```

Use full replacement with care: replacing the built-in section removes Tuse's instructions on using Lua, `fs.*`, `sh`, `tasks.*`, and `docs`.

- **Extend or override selectively** with a named table:

```lua
return {
  systems = { chat_rules = "Keep replies direct and concise." },
}
```

Named entries append in sorted key order after Tuse's built-in prompt. Setting the reserved `lua` key inside a named `systems` table replaces only the built-in section while keeping all other named sections.

For on-demand instructions, use a command such as `/work:review` to fill the draft. Press Enter to send it.

## Functions, hooks, commands, and management

- **Functions (`functions`):** expose Lua callbacks in the agent VM under their namespace, such as `work.status()`.
- **Hooks (`hook`):** subscribe directly by event name (`hook = { user_message = fn, agent_message = fn }`). Hooks run concurrently in the background without blocking turns.
- **Commands (`commands`):** register zero-argument callbacks such as `/work:diff`, which can use `ui.show`, `ui.pick`, and `ui.ask`.
- **Built-in management:** manage API profiles with `/providers list|connect|update|disconnect` and installed plugins with `/plugins list|get|add|delete|update` (or programmatically via Lua `providers.*` / `plugins.*` and JSON-RPC). Plugin changes update installed files immediately and take effect in the running session after an explicit `/reload`.

## UI and themes

Customize layout, line limits, overlay placement (`ui.picker = "bottom"` or `"top"`), input style (`boxed`, `lines`, `fill`, `bar`), spacing, and full color themes under `ui`:

```lua
return {
  ui = {
    input = "bar",
    picker = "top",
    lines = { output = 3, diff = 20, strings = 2 },
    space = { padding = 1, steps = 0 },
    theme = { accent = "#FFB86C", code = { keyword = "accent" } },
  },
}
```

## Examples and plugins

See [Examples](https://ethanhamilthon.github.io/tuse/examples.html) for copyable Lua snippets. Plugins are separately distributed packages with a `tuse-plugin.json` manifest, installed into `$TUSE_HOME/plugins/` via `/plugins add <source>`. No plugins are bundled. Only load config modules or plugins you trust.

## Best practices

- Keep your global `~/.config/tuse/init.lua` thin; explicitly load only trusted project files.
- Install only plugins you trust and need—every extra plugin adds surface area.
- Split reusable pieces into sibling `.lua` modules with `require(...)`.
- Group related commands under one namespace, such as `/work:review` and `/work:test`.
- Review your system prompt, custom functions, and plugins carefully: they shape model output directly.

## Alpha status, security, and updates

Tuse is currently in **Alpha**. Patch releases preserve compatibility, while minor releases may change config or scripting contracts.

- **Interactive updates and rollback:** run `tuse update` to compare your installed version with the latest release, optionally inspect all intervening changelog entries, verify the release SHA-256 checksum, back up the current binary to `$TUSE_HOME/backups/<version>-tuse-bin`, and replace the executable. If a release breaks your workflow, run `tuse rollback` to restore the binary from the last successful update without touching configs, plugins, or `tuse.db`.
- **Security:** Tuse has no built-in permission prompts or OS sandbox. The agent runs Lua and shell commands with your user permissions. If you want isolation, run Tuse inside a container, VM, or dedicated machine,.

## Benchmark

An earlier 50-case benchmark on Tuse 0.11.5, included for reference (not a measurement of 0.15.0). Tuse's single-tool Lua runtime keeps context compact, typically using 2–3x fewer input tokens at comparable pass rates:

| Agent | Full passes | Time* | Input* | Output* |
| :-- | --: | --: | --: | --: |
| **Tuse 0.11.5** | **49/50** | 57.3 s | 54.7k | 11.4k |
| **OpenCode** | **49/50** | 66.2 s | 126.5k | 10.9k |
| Claude Code | 47/50 | 69.0 s | 153.8k | 13.7k |
| Pi | 46/50 | 55.3 s | **52.6k** | 11.2k |
| Codex | 46/50 | **54.4 s** | 154.0k | **9.7k** |


## Docs and contributing

Read the [documentation](https://ethanhamilthon.github.io/tuse/) or let the agent inspect `docs.topics` and `docs.lua`. See the [changelog](https://github.com/ethanhamilthon/tuse/blob/main/release/CHANGELOG.md) for release history. Discussions, issues, and pull requests are welcome. Tuse is [MIT licensed](https://github.com/ethanhamilthon/tuse/blob/main/LICENSE).
