# Gior

Gior is a terminal coding agent with a persistent Lua 5.4 REPL. A single executable provides an interactive TUI, JSON-RPC and Agent Client Protocol (ACP) over stdio. Providers can use Chat Completions, Responses or Messages.

## Install 0.1.0

**Breaking release.** This is a fresh database and plugin API, with no migrations. Stop all Gior processes first. Back up your old Gior home, including provider settings, plugins and any SQLite side files. Do not reuse old plugins without porting them. The installer will not overwrite an existing plugins directory.

```sh
# macOS or Linux, amd64 or arm64
curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/gior/v0.1.0/scripts/get.sh -o /tmp/gior-install.sh
GIOR_VERSION=0.1.0 sh /tmp/gior-install.sh
export PATH="$HOME/.local/bin:$PATH"
gior --version
```

The installer checks the archive SHA-256 and installs to `~/.local/bin` (`BIN_DIR` overrides it). To try a separate profile, set `GIOR_HOME` before running the installer and keep it set when running Gior.

## First run

Start `gior` in your project. Use `/connect` to enter the provider name, protocol (`chat`, `responses`, `messages`), API base URL and key. Then choose `/model`. Credentials are stored locally, not encrypted. Use `/effort` to choose `none`, `low`, `medium`, `high`, `xhigh` or `max` as supported by the provider.

- `/new` inherits the current settings. Sessions are saved on the first prompt, not when opening the UI. `/resume` shows this directory's sessions.
- On startup defaults come from the latest session here, then the latest anywhere, then the first available model. Model requests never use a cache.
- Type during a turn to steer it. Escape stops it. `/reload` reloads idle packages. `/quit` exits.
- `gior rpc` and `gior acp` use one JSON object per line. Start the process in the directory it will serve.

## Files and trust

`$GIOR_HOME` defaults to `~/.gior` and can be overridden with `--home`. `main.db` stores session history, images, providers, shared JSON data and turn locks. Global packages live in `plugins/<name>/init.lua`. Project packages live **only** in `$PWD/.gior/plugins/<name>/init.lua`. No parent search, project database or root init script. A local directory replaces an entire global package with the same name.

**Images in the TUI.** A pasted image is saved under `/var/tmp` and inserted as an `@path` mention; it is not attached to the prompt, so the model opens it with `view`. Images the model views are drawn in the transcript through the kitty graphics protocol (kitty, Ghostty, WezTerm). Other terminals get a one-line `[image png WxH]` placeholder. Set `GIOR_IMAGES=kitty` or `GIOR_IMAGES=off` to override detection.

**Packages run as your OS user.** TUI asks before loading local plugins and remembers the choice per canonical directory. RPC and ACP always load local plugins by default, independently of that choice. Use `gior rpc --no-plugins` or `gior acp --no-plugins` in untrusted directories. `--no-plugins` disables both global and local user packages; it does not disable built-in client tools. `--exclude sh,write,edit` only skips the corresponding client registrations. Neither flag is a system sandbox. Do not run an agent against sensitive files without separate OS-level isolation.

- [Go runtime and transports](docs/api.md)
- [Writing Lua packages](docs/lua.md)
- [Verification and limitations](docs/audit.md)

## Development

Use the Go version in `go.mod`, a C compiler, pkg-config, and Lua **5.4** headers and static library (`brew install lua@5.4 pkgconf` or `apt install liblua5.4-dev pkg-config`). Run `make lint test package`, `python3 scripts/tty_test.py` and `python3 scripts/protocol_test.py`. `make install` installs the binary only. `make plugins-override` replaces the whole plugins directory; do not run it over your own plugins.
