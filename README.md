# Tuse - Unopinated, Lightweight and Extendable AI Harness

There are plenty of harnesses on the market, and each has its own idea of how you should work. Tuse is different. We give you just a very thin core that works out of the box, but you can keep improving it and make it your own.

- Any provider, any model
- Any client: use our TUI or write your own client
- Powerful Lua configs: create your own commands and functions for the agent
- Written in Rust, super fast and lightweight
- No extra hassle, just a harness you actually own

![demo](docs/demo.gif)

## Install

macOS and Linux (x86_64, arm64):

```sh
curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/tuse/main/install.sh | sh
```
It installs `tuse` to `~/.local/bin` and, if you have no config yet, offers to create one with these packages:
- login: a simple wrapper around cliproxyapi so you can use your subscriptions in Tuse
- skills: lets you use skills in Tuse
- mcp: connects to MCP servers through Tuse
- status: sends status updates to herdr, herdr app, rex, cmux, orca, or just via OSC 7501
- autorename: uses an LLM to name the session on the first request

The installer asks about each package separately and leaves an existing config alone.
For unattended installs, set `TUSE_PACKAGES="login skills"` in the installer's environment
(no packages by default), or `TUSE_NO_CONFIG=1` to skip config creation entirely.
Each selected package gets one setup call in `~/.tuse/init.lua`. For example:

```lua
require("packages/skills"){dirs = {".agents/skills", os.getenv("HOME") .. "/.agents/skills"}}
require("packages/mcp"){servers = {localdev = {url = "http://localhost:3000/mcp"}}}
require("packages/autorename"){effort = "low"} -- uses the current provider and model
```

`/login` sets up a local CLIProxyAPI instance and registers the `clip` provider.
`autorename` requires the `sqlite3` CLI and uses one LLM request per new session.

## Start

Run `tuse` in your terminal. On your first run, use `/login` if you installed the login package, or `/providers` if you're using an API key.

Once you've connected your provider, ask Tuse: `How can I configure Tuse for my workflow: [Your preferences]`

## Config

`~/.tuse/init.lua` (or `--config PATH`) is plain Lua:

```lua
local t = require("tuse")

t.provider.openai = {base_url = "https://api.openai.com/v1", api_key = os.getenv("OPENAI_API_KEY")}
t.system = t.system .. "\nAnswer briefly."
t.complete.plan = "Make a plan first and wait for my go."
t.command.review = function() return "Review the uncommitted changes." end
t.on("lua_end", function(e) if e.ms > 30000 then t.info("slow tool call") end end)
t.client.lines.picker = 10
```

The full reference lives in [crates/core/docs](crates/core/docs) and the
[TUI settings](crates/tui/README.md). The agent has the docs built in, so you can ask it
to change the config for you, then `/reload`.

## Headless

`tuse rpc` speaks JSON-RPC 2.0 over stdio, one object per line. `--mode NAME`
changes the Lua profile, not the transport (`tui` and `headless` by default).
Use `--db PATH`, `--config PATH` and `--load PATH` for the database, user config and
client Lua defaults. Startup options are not inherited by child processes.

```json
{"jsonrpc":"2.0","id":1,"method":"command","params":{"name":"resume","action":"list"}}
```

Commands return their value or error under the request ID. See the [client protocol](docs/protocol.md).

## License

[MIT](LICENSE)
