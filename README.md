# Gior

Gior is a terminal coding agent with a persistent Lua 5.4 REPL. A single executable provides an interactive TUI, JSON-RPC and Agent Client Protocol (ACP) over stdio. Providers can use Chat Completions, Responses or Messages.

## Install

```sh
# macOS or Linux, amd64 or arm64
curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/gior/main/scripts/get.sh | sh
```

The installer downloads the latest release, checks its SHA-256 and installs to `~/.local/bin` (`BIN_DIR` overrides it). If that directory is not in your `PATH`, the installer prints the line to add. Pin a version with `GIOR_VERSION=0.2.0` before `sh`. To try a separate profile, set `GIOR_HOME` and keep it set when running Gior.

**0.2.0 changes the Go, Lua and RPC APIs.** Back up your Gior home before upgrading. Session data and provider settings from 0.1 are retained. Port plugins to `require('client')` and package exports; replace `g.call` and transport-specific modules. See [Lua packages](docs/lua.md).

## First run

Start `gior` in your project. Use `/connect` to enter the provider name, protocol (`chat`, `responses`, `messages`), API base URL and key. Then choose `/model`. Credentials are stored locally, not encrypted. Use `/effort` to choose `none`, `low`, `medium`, `high`, `xhigh` or `max` as supported by the provider.

- Type `/` at the start or after whitespace to run a command at the cursor. The surrounding draft stays in place while you answer prompts or choose options.
- `/new` inherits the current settings. Sessions are saved on the first prompt, not when opening the UI. `/resume` shows this directory's sessions.
- On startup defaults come from the latest session here, then the latest anywhere, then the first available model. Model requests never use a cache.
- Press Enter during a turn to queue steering. Edit the input to withdraw it before the turn takes it. Escape or `/stop` stops it. `/reload` reloads idle packages. `/quit` exits.
- `gior rpc` and `gior acp` use one JSON object per line. Start the process in the directory it will serve.

## Use giorlib in a Go program

Import `giorlib` directly without installing the CLI. Use Go 1.24.2 or newer with CGO enabled, a C compiler, pkg-config and Lua 5.4 development files (`sudo apt install build-essential pkg-config liblua5.4-dev` on Ubuntu). On macOS, run `brew install lua@5.4 pkgconf` and export `PKG_CONFIG_PATH="$(brew --prefix lua@5.4)/lib/pkgconfig:$PKG_CONFIG_PATH"`.

```sh
mkdir gior-demo && cd gior-demo
go mod init example.com/gior-demo
go get github.com/ethanhamilthon/gior/giorlib@v0.2.0
```

Save this as `main.go`. It sends one tool-free request and keeps provider settings in memory, separate from your CLI profile.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/ethanhamilthon/gior/giorlib"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	key := os.Getenv("DEEPSEEK_API_KEY")
	if key == "" {
		return fmt.Errorf("set DEEPSEEK_API_KEY")
	}
	rt, err := giorlib.Open(giorlib.Options{Database: ":memory:"})
	if err != nil {
		return err
	}
	defer rt.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return rt.Load(ctx, "demo", map[string]string{"init": `
        local g = require('gior')
        g.provider.create{name='ds', protocol='responses', url='https://api.deepseek.com',
                          key=os.getenv('DEEPSEEK_API_KEY')}
        local answer=g.llm{provider='ds',model='deepseek-flash',effort='low',
                           prompt='What is a goroutine?'}
        print(answer)
    `})
}
```

Set `DEEPSEEK_API_KEY` in your environment and run `go run .` (provider charges may apply). For streaming, session history and Lua tools, use [`Runtime.Turn`](docs/api.md) with a draft ID.

## Files and trust

`$GIOR_HOME` defaults to `~/.gior` and can be overridden with `--home`. `main.db` stores session history, images, providers, shared JSON data and turn locks. Global packages live in `plugins/<name>/init.lua`. Project packages live **only** in `$PWD/.gior/plugins/<name>/init.lua`. No parent search, project database or root init script. Global and local packages have separate `plugin-` and `local-` names.

**Images in the TUI.** A pasted image is saved under `/var/tmp` and inserted as an `@path` mention; it is not attached to the prompt, so the model opens it with `view`. Image-only user messages are not shown in the transcript, and the TUI does not use the kitty graphics protocol.

**Packages run as your OS user.** TUI asks before loading local plugins and remembers the choice per canonical directory. RPC and ACP always load local plugins by default, independently of that choice. Use `gior rpc --no-plugins` or `gior acp --no-plugins` in untrusted directories. `--no-plugins` disables both global and local user packages; it does not disable built-in client tools. `--exclude sh,write,edit` only skips the corresponding client registrations. Neither flag is a system sandbox. Do not run an agent against sensitive files without separate OS-level isolation.

- [Go runtime and transports](docs/api.md)
- [Writing Lua packages](docs/lua.md)
- [Verification and limitations](docs/audit.md)

## Development

Use the Go version in `go.mod`, a C compiler, pkg-config, and Lua **5.4** headers and static library (`brew install lua@5.4 pkgconf` or `apt install liblua5.4-dev pkg-config`). Run `make lint package`. `make test` runs one [live giorlib E2E test](docs/audit.md) and may incur provider charges. `make install` installs the binary only.
