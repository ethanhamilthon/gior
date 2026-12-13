# Go and JSON-RPC contract

`github.com/ethanhamilthon/gior/giorlib` exports concrete values. All paths are local to the process. Pass a nonempty home directory explicitly in Go. The client sets it from `-home`, `GIOR_HOME` or `~/.gior`. RPC uses JSON-RPC 2.0 single objects, one UTF-8 line each, with named params. Request keys are case insensitive; returned structs use the exported Go names. No batches. An omitted `id` makes a notification. Replies and events share stdout. Read continuously, including while waiting for replies. EOF closes the agent; do not pipe a prompt and immediately close stdin expecting a completed answer.

| Method | Go operation | Params | Result |
|---|---|---|---|
| listSessions | ListSessions(ctx, home) | — | Info array, latest update first |
| getSession | GetSession(ctx, home, id) | ID | Snapshot with Info and Records |
| listPlugins | ListPlugins(home) | — | directory names, no execution |
| listProviders | ListProviders(ctx, home) | — | Provider array without keys over RPC |
| saveProvider | SaveProvider(ctx, home, p) | Name, Protocol, URL, optional Key | null |
| deleteProvider | DeleteProvider(ctx, home, name) | Name | null |
| models | Models(ctx, p) | URL, Protocol, optional Key | sorted IDs; alternatively pass Name alone for a saved provider |
| start | Start(ctx, Options) | ID to resume, or CWD, Provider, Model, Effort to create | Info; events arrive separately |
| info | Agent.Info() | — | Info |
| update | Agent.Update(ctx, Settings) | nonempty Provider, Model, Effort, Title fields | null |
| prompt | Agent.Prompt(ctx, text) | Text | null on queueing |
| mentions | Agent.Mentions(ctx) | — | plugin label → path map |
| stop | Agent.Stop() | — | null, cancellation requested |
| close | Agent.Close() | — | null, stream drained |

`Info` contains ID, Title, CWD, Provider, Model, Effort and Usage (cumulative Input and Output). A provider change clears model and effort unless passed together. Set effort to `none` to omit reasoning settings. Except for title-only updates, changes and mention callbacks require an idle worker. Start owns one session. `ErrBusy` and `ErrClosed` distinguish lifecycle errors. Close is idempotent. A second RPC start before close is rejected. Concurrent writers to the same stored ID are unsupported.

## Direct completion (Go only)

```go
text, usage, err := giorlib.Complete(ctx, prompt, giorlib.CompletionOptions{
    Home: home, Provider: "local", Model: "qwen3:8b",
    System: "Translate into Japanese.", Effort: "none",
})
```

`Complete(context.Context, string, CompletionOptions) (string, Usage, error)` requires a home, configured provider name and model. All option fields are strings. Empty `System` omits instructions; empty `Effort` or `none` omits effort controls. It sends one user message through the configured chat, messages or responses adapter and returns untrimmed assistant text and per-request usage. No tools, history, sessions, events, retries or model discovery. Cancellation, provider failures and unexpected tool calls return an error without partial text. The agent stream idle timeout applies.

`Usage.Cached / Usage.CacheBase` measures cache hits over input tokens with known cache usage. `Usage.LastCached / Usage.LastCacheBase` tracks the latest committed model request; a zero denominator means unavailable. Explicit zero hits count; missing reports do not contribute to either sum. Chat and responses input counts already include hits; messages input adds cache reads and writes. Session totals persist across resume. A new session starts without totals, but the provider may already have cached a shared prefix on the first request.

## Event sequence

```json
{"jsonrpc":"2.0","method":"event","params":{"Kind":"text.delta","SessionID":"...","TurnID":"...","Text":"hello"}}
```

- `app.started`, `session.started`, then optional `session.updated`.
- `turn.started`, `input.accepted`, `step.started`, repeated `reasoning.delta` or `text.delta`, optional `tool.started` (JSON argument string) and `tool.finished` (printed text), `step.finished` after transactional commit. Images live in saved tool records.
- Additional accepted input is included before the next request, even after a text-only step. Unaccepted queued text produces `input.rejected` on turn failure or stop.
- `error` carries diagnostics. `turn.finished` carries `completed`, `failed` or `stopped` in Text and cumulative Usage. Read through this event before updating the session.
- `session.closed`, `app.quit` on orderly shutdown. The channel closing is authoritative; terminal events are best effort during cancellation with a full buffer.

Go only: `Options.Package` is a `LuaPackage` mapping names to `LuaFunction` callbacks (`func(context.Context, []any) (any, error)`). The plugin VM exposes these as `require("client").name(...)`. Callbacks run synchronously with the current Lua invocation context; do not block on the same agent. Use the [Lua bridge types](lua.md) for arguments and one result. Errors raise Lua errors. A nil package provides an empty module.

`Options.Lua` is source text, not a path. It runs after both modules are registered and before user startup. Uncaught errors fail `Start`. Supply both options again on resume: they are neither stored nor accepted through JSON-RPC.

In Go, canceling the Start context closes the runtime. A Prompt context only governs submission. Stop does not wait. Never use the event channel as durable history: stream fragments can arrive before an interrupted step is discarded. Read `GetSession` for committed records. A database transaction groups an assistant response, tool results and accounting, not external effects such as shell commands. Resume reconstructs history, not Lua globals. No automatic request replay.

## Protocol details

The base URL includes `/v1` when needed. Models uses GET `/models`. Chat and Responses use Bearer authentication, Messages uses `x-api-key` and `anthropic-version`. Model listing times out after 30 s; generation cancels after three minutes without a stream line. A partial tool call is never executed. Reasoning records are not replayed into a different protocol. Provider-specific capabilities, including supported reasoning levels, vary by model.
### Session updates and stream recovery

`Agent.Update` and RPC `update` commit settings together. During generation only a title can change. Changed fields produce `update.provider`, `update.model`, `update.effort`, `update.title` in that order, including implicit resets. Events carry `Old`, `New` (absent means empty), and `Automatic` for first-input titles. One `session.updated` follows; no events on failure or no-op. Starting or resuming alone is not an update.

Treat step deltas as provisional until the first tool or step completion. `stream.reset` discards only the current attempt. `stream.retry` carries `Text` like `1/3` before a 1, 2 or 4 second delay. Cancellation interrupts backoff. No previous tools or accepted inputs are replayed.
