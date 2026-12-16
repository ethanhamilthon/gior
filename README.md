# Gior — Maximum control over your AI harness with minimal code

Gior is a fast, extensible, open-source AI harness for coding and everyday tasks. We built it to adapt to any workflow, support self-improvement, and keep token usage low. Gior brings a few fresh ideas to the table. Read on to see how they work.

https://github.com/user-attachments/assets/8711e6a8-40c3-46cf-9965-f76fa3933bbc

## Installation and first run

1. Install the binary using this script:

   ```bash
   # macOS or Linux, amd64 or arm64
   curl -fsSL https://raw.githubusercontent.com/ethanhamilthon/gior/main/scripts/get.sh | sh
   ```

2. Run `gior`, type `/connect`, and enter your API provider's details. If you have a subscription, see [Using a subscription](##using-a-subscription) below.

3. Once you're connected, use `/model` to choose a model and `/effort` to set the reasoning effort for your task. That's it! To learn more about Gior, just ask it about itself.

## Core concepts

Gior isn't your typical harness with a long list of tools and a 20K-token system prompt. Here's what we do differently:

**1. Lua REPL tool**

Instead of a bunch of separate tools, the agent gets just one: a Lua REPL. The agent writes Lua code, the REPL runs it, and everything the agent passes to `print()` goes back to the model. Global variables persist across calls within the same session while the runtime is alive. That means one short script can take the place of ten separate tool calls.

Agents can run work in the background with `id = spawn("sh", "go test ./...")`. `tasks()` lists session tasks, `wait(id)` returns the result and `cancel(id)` stops one. A completion notifies the agent or starts a follow-up turn, which can incur model charges. `/stop` cancels the current turn and its session's tasks. Results live only in the running client.

Why Lua instead of Python, JavaScript, or something else?

1. Lua is tiny and cheap to run.
2. Agents tend to write better Python and JavaScript when they have full runtimes like CPython and Node.js at their disposal. But large runtimes are hard to restrict. In Gior, for example, the agent's Lua environment has no access to `io` or `os` unless the client explicitly provides it through plugins.
3. Lua makes it easy to write plugins, and it makes sense to write them in the same language the agent itself uses.

**2. Client-agnostic design**

Gior isn't one big harness. It comes in two parts:

1. `giorlib` is our core library. It runs the agent loop, manages SQLite storage, handles communication with LLM providers, and runs Lua code. It's completely independent of the clients, so you can even use it in your own Go application (more on that below).
2. `giorclient` contains our TUI, RPC, and ACP implementations, all built on `giorlib`. The TUI is our main interface. If it's not your thing, you can build your own client in any language using RPC mode. No Go required. Or you can connect Gior to existing clients like T3 Code, Paseo, and Zed via ACP.

Plugins are designed to work across clients. We limit how much plugins can change the UI so that new clients can quickly support everything `giorlib` has to offer.

We'd also like to build web and desktop clients in the future.

**Compaction → Just let the agent manage its context**

Instead of relying on manual or automatic compaction, we leave context management to the agent. Yes, the agent decides which tool results to keep in context. It can simply call `drop(id)`, and a placeholder takes the place of that result in the next request.

This is still experimental.

## Using a subscription

If you have a Claude, Codex, or similar subscription, you can use [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) or [EasyCLIProxyAPI](https://github.com/router-for-me/EasyCLIProxyAPI) to expose it through an OpenAI- or Anthropic-compatible API, then connect Gior to that API.

We're working on an official plugin for subscriptions. We're keeping it separate from `giorlib` and the clients because subscription integrations change quickly, and we want the core to stay stable.

⚠️ If you have a Google AI subscription, we don't recommend using it anywhere other than `agy`. You could get banned.

## Developing Gior and building with it

In 0.3.0, plugins register skills with `require('client').skill` instead of `require('gior').skill`. Use `require('client').mode()` to distinguish TUI, RPC and ACP. The TUI shows a configured context limit and estimated session cost when model rates are available. Rates are USD per million tokens; the ≥ symbol means that some earlier usage was not priced.

If you're a developer looking to build something with Gior, you have three options:

1. **Plugins.** The easiest way to get started is to ask Gior. It already knows how to write its own plugins. You can create global plugins or plugins for individual projects. Each plugin is just a directory of Lua code. Gior runs `init.lua`.
2. **Clients.** Ask Gior about the RPC methods or have it build a prototype client. RPC is a thin wrapper around `giorlib` that exposes much of its functionality through simple methods. Use RPC if you're working in another language. If you're writing Go, see below.
3. **SDK.** You can use `giorlib` directly. Here's how to build a simple client in Go.

This example uses the Gior 0.3.1 API. You'll need Go, a C compiler, `pkg-config`, and the Lua 5.4 development files. In an empty directory, initialize a Go module:

```bash
go mod init example.com/demo
```

To test an unpublished build, optionally point Go at a local checkout. Replace `/path/to/gior` with the path to the repository root:

```bash
go mod edit -replace github.com/ethanhamilthon/gior=/path/to/gior
```

Install the SDK:

```bash
go get github.com/ethanhamilthon/gior/giorlib
```

Save the following as `main.go`:

```go
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/ethanhamilthon/gior/giorlib"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if os.Getenv("DEEPSEEK_API_KEY") == "" {
		return fmt.Errorf("set DEEPSEEK_API_KEY before running the client")
	}
	rt, err := giorlib.Open(giorlib.Options{Database: ":memory:"})
	if err != nil {
		return err
	}
	defer rt.Close()

	ctx := context.Background()
	err = rt.Load(ctx, "demo", map[string]string{"init": `
        local g = require('gior')
        g.provider.create{
            name = 'ds', protocol = 'chat', url = 'https://api.deepseek.com',
            key = os.getenv('DEEPSEEK_API_KEY')
        }
    `})
	if err != nil {
		return err
	}

	id := rt.Draft(giorlib.Info{Provider: "ds", Model: "deepseek-v4-flash"})
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		if strings.TrimSpace(in.Text()) == "" {
			continue
		}
		turn, err := rt.Turn(ctx, giorlib.TurnOptions{
			SessionID: id,
			Input:     giorlib.Input{Text: in.Text()},
		})
		if err != nil {
			return err
		}
		for e := range turn.Event() {
			switch e.Kind {
			case "text.delta":
				fmt.Print(e.Text)
			case "error":
				fmt.Fprintln(os.Stderr, e.Text)
			}
		}
		fmt.Println()
	}
	return in.Err()
}
```

Set `DEEPSEEK_API_KEY` in your environment and run `go run .`. Type a message and press Enter to stream the reply. Each line starts a new turn in the same session.

## The project, future plans, and open source

Gior is fully open source under the MIT license. Your issues and pull requests help the project grow. If you have an idea, start a thread in GitHub Discussions. I'd love to talk it through with you!
