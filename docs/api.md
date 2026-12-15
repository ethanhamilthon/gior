# Runtime and transport API (0.2.0)

```go
rt, err := giorlib.Open(giorlib.Options{Database: "main.db", Client: module})
if err != nil { return err }
defer rt.Close()
err = rt.Load(ctx, "example", map[string]string{
    "init": `require('gior').fn('square', function(x) return x*x end)`,
})
if err != nil { return err }
id := rt.Draft(giorlib.Info{CWD: cwd, Provider: "local", Model: "example"})
turn, err := rt.Turn(ctx, giorlib.TurnOptions{SessionID: id, Input: giorlib.Input{Text: "Hello"}})
if err != nil { return err }
for ev := range turn.Event() { fmt.Println(ev.Kind, ev.Text) }
```

Configure a provider first via Lua or the CLI. Open takes a database path (or `:memory:`), optional `Diagnostic func(error)` and a single `Client giorlib.Module` of named `func(CallContext, []any) (any,error)` callbacks. The host supplies the [client API](lua.md). Respect `Context` cancellation. Operations can overlap. `Session` and `Turn` are optional. Only primitive values and acyclic string maps and arrays cross the VM boundary.

`Load(ctx, name, modules)` takes one unique package name and Lua sources keyed by module name, including `init`. Registrations apply only on success. External effects are not rolled back. `Load` returns `ErrBusy` during turns or queued/running commands. `Unload()` rejects active turns, cancels and drains commands, drops all packages and retains session environments. Load the packages again after unloading. `Close()` stops both commands and turns.

`rt.Commands()` lists resolved commands with NS, Name and Desc. `exec := cmd.Run(id)` enqueues a command asynchronously in the runtime FIFO, independently of turns. `exec.Stop()` cancels and `exec.Wait()` reports completion. Get fresh command handles after unloading.

`Draft(Info)` allocates an in-memory session. `Session(ctx,id)` reads its snapshot or a saved session; `Sessions(ctx)` lists only saved sessions. Pass the same ID to Turn to save on first input and resume later. Independent sessions can run in parallel, with one active turn per session. Settings updated via Lua apply to future turns. `steer, err := turn.Steer(input)` queues text or images before the next model request. `steer.Cancel()` returns true only if it removed that input before the turn took its batch. Canceled inputs produce no acceptance or rejection event. `turn.Stop()` cancels. Images are raw base64 (2 MiB and 2800 px per side per image).

Drain `turn.Event()` through closure. Events include `turn.started`, `input.accepted`, `input.rejected`, `step.started`, `text.delta`, `reasoning.delta`, `tool.streaming`, `tool.delta`, `tool.started`, `skill.read` (Text is the skill name), `tool.output.delta`, `tool.finished`, `step.finished`, `error`, `turn.finished` (completed/stopped/failed).

## JSON-RPC 2.0 (`gior rpc`)

Named parameters, UTF-8 lines, no batches. Keep stdin open, read continuously; responses and `event` notifications can interleave. The one-shot turn API does not require `start`:

```json
{"jsonrpc":"2.0","id":1,"method":"turn","params":{"Provider":"demo","Model":"sample","Text":"Hello"}}
```

- `turn`: ID (optional saved session), Provider, Model, Effort, Text, Images. Returns `{ "ID": "..." }`. `steer` takes ID, Text, Images; `stop` takes ID.
- `listSessions`, `getSession` (ID), `listPlugins`, `reload`.
- `start` selects a draft or existing ID, `info` reads it, `prompt` submits Text and optional Images, `close` requests a stop. EOF closes the runtime.
- `commands` lists Lua commands. `command.run` accepts `ns`, `name` and optional `sessionId` (defaults to selected session). Returns `{ "id": "1" }`. `command.stop` takes that string `id`. Notification `command.finished` includes `id` and optional `error`. Messages may interleave. Use these commands instead of provider and model RPC methods.
- Both transports use Gior extensions: respond to server requests `client.ask` (`title`) with a string, `client.pick` (`title`, `options`) with a one-based index, or either with null to cancel. `client.render` (`markdown`) and `client.append_input` (`text`, optional `opts`) are notifications. Parameters include `sessionId` when known. Process server requests even during package initialization.

## ACP (`gior acp`)

ACP v1 over stdio: `initialize`, `session/new`, `session/load`, `session/prompt` (text and image blocks), `session/cancel`. Supply the process working directory as `cwd`. New session IDs are reserved in memory until the first turn. `session/update` carries agent text and thought chunks. Configure providers with the TUI or RPC before connecting. This client does not implement external MCP servers, client filesystem delegation or permission negotiation.
