# Runtime and transport API (0.1)

```go
rt, err := giorlib.Open(giorlib.Options{
    Database: ":memory:", // or an explicit path to a SQLite file
    Packages: []giorlib.Package{{Name: "example", Files: map[string][]byte{
        "init.lua": []byte(`require('gior').fn('square', function(x) return x*x end)`),
    }}},
})
if err != nil { return err }
defer rt.Close()
err = rt.SaveProvider(ctx, giorlib.Provider{Name:"local", Protocol:"chat", URL:"http://localhost:8080/v1"})
if err != nil { return err }
turn, err := rt.Turn(ctx, giorlib.TurnOptions{
    Provider: "local", Model: "example", CWD: cwd,
    Input: giorlib.Input{Text: "Hello"},
})
if err != nil { return err }
for ev := range turn.Event() { fmt.Println(ev.Kind, ev.Text) }
```

`Open` does not discover plugins. Supply ordered `Packages`, optional `Modules` (map of names to `Module`), and a concurrent-safe `Diagnostic func(error)`. Modules expose `func(CallContext, []any) (any,error)`. `Context` is cancellable; `Runtime`, `Package`, and optional `Session` and `Turn` identify the caller. Do not assume a session during initialization. Functions may be called concurrently and must respect cancellation. Values crossing the bridge should be strings, booleans, numbers, nil, `[]any`, or `map[string]any` without cycles.

An empty SessionID creates a session. `turn.SessionID()` returns the ID. To resume pass an existing SessionID, omitting unchanged settings. Parallel sessions are independent. One active turn per session, also across processes using the same local SQLite database. Stale PID ownership is reclaimed on a new attempt. `turn.Steer(Input)` queues input before the next model request, without interrupting tools. `turn.Stop()` cancels. Images are raw base64 strings, not data URLs; decoded size limit 2 MiB and 2800 px per side per image.

Consume `turn.Event()` through channel closure. Events include `turn.started`, `input.accepted`, `input.rejected`, `step.started`, `text.delta`, `reasoning.delta`, `tool.streaming`, `tool.delta` (argument fragments), `tool.started` (full arguments), `tool.output.delta` (Lua `print` output including newlines), `tool.finished`, `step.finished`, `error` and `turn.finished` (Text: `completed`, `stopped`, `failed`). Events are independent of Lua hooks. Close the runtime on shutdown. Turn settings are snapshots. `Update` changes stored settings, not an ongoing request. `Sessions`, `Session`, `Providers`, `SaveProvider`, `DeleteProvider`, `Models`, `Complete`, `Data`, `SetData` and `Keys` operate on the runtime database.

`Open` skips failed package registrations. `Reload(ctx, ReloadOptions{...})` rejects busy runtimes, builds a new registry and only swaps on success. It keeps session REPLs. Filesystem actions, requests and explicit data writes during initialization are not rollbackable.

## JSON-RPC 2.0 (`gior rpc`)

Named parameters, UTF-8 lines, no batches. Keep stdin open, read continuously; responses and `event` notifications can interleave. The one-shot turn API does not require `start`:

```json
{"jsonrpc":"2.0","id":1,"method":"turn","params":{"Provider":"demo","Model":"sample","Text":"Hello"}}
```

- `turn`: ID (optional saved session), Provider, Model, Effort, Text, Images. Returns `{ "ID": "..." }`. `steer` takes ID, Text, Images; `stop` takes ID.
- `listSessions`, `getSession` (ID), `listPlugins`, `reload`.
- `listProviders` omits keys; `saveProvider` uses Name, Protocol, URL, Key; `deleteProvider` takes Name. `models` with no params returns models and per-provider errors, or pass Name for a single provider.
- Selected-session workflow: `start` selects a draft or an existing ID, `info` reads it, `prompt` submits Text and optional Images, `update` changes Title, Provider, Model or Effort, `close` requests a stop. EOF closes the runtime.

## ACP (`gior acp`)

ACP v1 over stdio: `initialize`, `session/new`, `session/load`, `session/prompt` (text and image blocks), `session/cancel`. Supply the process working directory as `cwd`. New session IDs are reserved in memory until the first turn. `session/update` carries agent text and thought chunks. Configure providers with the TUI or RPC before connecting. This client does not implement external MCP servers, client filesystem delegation or permission negotiation.
