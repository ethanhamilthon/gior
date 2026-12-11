# Gior RPC v1: thin wrapper over Giorlib

Status: implemented.

## Scope and startup

`gior rpc` is a headless JSON-RPC server over stdin and stdout, shipped in the `giortui` wheel. An external client starts it as a subprocess. The server delegates to the [public Giorlib API](../../docs/runtime.md); it does not implement its own agent loop, storage, or UI policy. A client can reproduce the TUI scenarios that use that API without importing Giorlib or opening SQLite. Choosing a session on startup and choosing which session to inherit from are client decisions. The TUI remains a direct Giorlib client. Terminal rendering, keyboard input, clipboard, plugin installation, networking, multiple clients, reconnect, and replay are out of scope.

- `gior rpc` and `gior rpc --help` are dispatched before importing the TUI. Use `make dev ARGS='rpc'` in the workspace.
- One process opens one `Giorlib` on one asyncio event loop. No session is active on startup; at most one may be active. Concurrent management of the same session from multiple processes (including the TUI) is unsupported.
- Defaults follow the CLI: working directory, `GIOR_HOME`, `GIOR_DB`, `GIOR_METRICS`, installed plugin packages, `plugins.toml`, and the dev launcher's default plugins. `--cwd`, `--db-path`, and `--plugins-file` override the corresponding defaults. `--no-plugins` is mutually exclusive with `--plugins-file`. Activating a session does not change the process working directory. Plugins receive their normal Giorlib hooks independently of the RPC stream.
- This is a trusted local interface, not a sandbox. The agent, tools, and plugins run with the launching user's privileges. Do not expose stdio RPC directly to a network.

## Transport

- Use JSON-RPC 2.0 over UTF-8 JSONL, one object per line. Send named `params` as an object. Batches are not supported. Requests must have an integer or nonempty string `id`, unique among outstanding requests. Client notifications are not executed.
- Replies echo the ID and contain exactly one of `result` or `error`. They can arrive out of order. A single writer owns the protocol descriptor. Ordinary stdout is redirected to stderr before plugin loading, including initialization and shutdown. Tool output captured by Giorlib still appears in runtime events.
- The frame limit is 4 MiB, the outbound queue limit is 8 MiB, and at most 32 ordinary requests may be outstanding. `turn.stop`, `rpc.cancel`, and `rpc.shutdown` do not use ordinary-request slots. An oversized result returns `response_too_large`; oversized or undeliverable events close the transport rather than leaving a gap in the stream. The writer times out after 5 seconds per frame. Clients must keep reading even while waiting for a specific reply.

## Methods

Omitted and nullable parameters follow Giorlib semantics unless noted. Void methods return `null`.

| Method | Parameters | Public API and result |
| --- | --- | --- |
| `rpc.info` | — | `api_version: 1`, `methods`, effective `cwd`, `limits`, and UI `constants` including `EFFORTS` and `VIEW_MAX_BYTES`. |
| `session.list` | `cwd?`, `limit?`, `resumable_from?` | `g.session.list`; array of `Session`. `limit` defaults to 20; `null` removes the limit. |
| `session.new` | `cwd?`, `inherit?` | `g.session.new`; `{session_id}`. Does not activate. |
| `session.get` | `session_id` | `g.session.get`; full `SessionSnapshot`. Does not activate or publish events. |
| `session.start` | `session_id`, `reason?` | `g.start`; `{session_id, activation_id}`. `reason` can be `new`, `resume`, or `null`. A no-op start retains the activation ID; a new activation gets a new ID. |
| `session.close` | `activation_id` | `active.close()`; closes the activation, not the process or saved session. |
| `session.state` | — | `null` or `{activation_id, info, usage, provider, busy, stopping, readiness_error}`, with `readiness_error` from `active.check_ready()`. |
| `session.set_provider` | `activation_id`, `name` (string or `null`) | `active.set_provider(name)`. |
| `session.set_model` | `activation_id`, `model` (string or `null`) | `active.set_model(model)`. |
| `session.set_effort` | `activation_id`, `effort` (string or `null`) | `active.set_effort(effort)`. |
| `session.rename` | `activation_id`, `title` | `active.rename(title)`. |
| `provider.list` | — | `g.provider.list`; array of public provider objects. |
| `provider.get` | `name` | `g.provider.get`; public provider object or `null`. |
| `provider.save` | `provider` | `g.provider.save(Provider(...))`; creates or updates a provider. |
| `provider.delete` | `name` | `g.provider.delete`; boolean. Does not reset the active session's provider selection. |
| `provider.models` | Exactly one of `name`, `provider` | `g.provider.models`; queries a saved or inline provider without saving it. |
| `prompt.submit` | `activation_id`, `text` | `g.prompt(text)`; `{message_id}` after accepting and persisting the input. |
| `turn.stop` | `activation_id` | `active.stop()`; acknowledges the stop request, not its outcome. A no-op while idle. |
| `rpc.cancel` | `request_id` | Requests cancellation of an outstanding `prompt.submit`; `{requested: bool}`. Does not stop the turn. |
| `rpc.shutdown` | — | Stops accepting work, closes Giorlib, drains events, replies, and exits. |

### Data and secrets

The protocol exposes public `Session`, `SessionSnapshot`, `Step`, `Message`, `Activity`, usage, and event data. Sequences are arrays; absent values are `null`. A snapshot contains `info`, `steps`, `usage`, `transcript`, and `activity`. Order, IDs, step boundaries, attachment references and activity positions are preserved. File references are local paths, not file transfers. SQLite internals and private model context are not serialized.

A public provider object contains `name`, `base`, `proto`, `masked_key`, `key_ref` (`$ENV_VAR` or `null`), and `headers` (names only). It does not return the raw key, resolved environment variable, or header values. The same projection applies to `session.state.provider`. On write, `key` accepts a literal, `$ENV_VAR`, or `null` to clear it. `headers` replaces the entire mapping; `{}` clears it. On update, omitting either field preserves its previous value. The mask is for display only. RPC does not log raw requests or include upstream provider error details in RPC errors.

## Events, concurrency, and shutdown

- RPC is the sole consumer of `active.event()` for each activation. It forwards all public events as `session.event` notifications with `{activation_id, seq, session_id, turn_id, step_id, kind, data}`. Sequence order is preserved. The `session.start` reply precedes any notification for the new activation. A no-op start does not restart the consumer.
- At the end of a stream, RPC emits `session.closed` with `{session_id, activation_id}`. On switch or close, it drains the old stream and queues `session.closed` before replying. This is a transport notification, not an agent event.
- Lifecycle and settings changes are serialized. The activation ID prevents a delayed request from modifying a different activation, even of the same session. Switching sessions or editing settings during a turn is rejected. `session.state` is a snapshot, not a subscription.
- During a turn, `prompt.submit` queues steering. Waiting for a step boundary does not hold the lifecycle lock or block the reader. The prompt reply and `user.message` may arrive in either order; use `message_id` to correlate them. If there is no next boundary, the reply is `prompt_not_accepted`. If cancellation wins before input acceptance, the original request returns `request_cancelled`; if input is already committed, it returns its message ID. `requested: true` alone does not guarantee cancellation.
- `turn.stop` delegates to Giorlib. The actual outcome arrives in `turn.finished`; read the history after that event. RPC adds no retries or interruption guarantees beyond the [runtime's stop and retry behavior](stop-unbounded-turns-retry.md).
- EOF, `SIGTERM`, and write failure trigger cleanup. Final frames are not guaranteed in these cases. A slow or broken stdout cannot hold cleanup open indefinitely.

```jsonl
{"jsonrpc":"2.0","id":1,"method":"session.start","params":{"session_id":"abc123","reason":"resume"}}
{"jsonrpc":"2.0","id":1,"result":{"session_id":"abc123","activation_id":"a1"}}
{"jsonrpc":"2.0","id":2,"method":"prompt.submit","params":{"activation_id":"a1","text":"Hello!"}}
{"jsonrpc":"2.0","method":"session.event","params":{"activation_id":"a1","seq":1,"session_id":"abc123","turn_id":"t1","step_id":null,"kind":"turn.started","data":{"cwd":"/work","model":"example"}}}
{"jsonrpc":"2.0","id":2,"result":{"message_id":"m1"}}
```

## Errors and verification

Protocol errors use standard JSON-RPC codes: `-32700` parse error, `-32600` invalid request, `-32601` method not found, `-32602` invalid params, and `-32603` internal error. Domain errors use `-32000` with a stable `error.data.kind`: `session_not_found`, `provider_not_found`, `no_active_session`, `stale_activation`, `session_busy`, `prompt_not_accepted`, `request_cancelled`, `response_too_large`, `server_busy`, or `shutting_down`. Do not parse `error.message` as a code. A turn failure after input acceptance is reported by `turn.finished`, not by changing the prompt reply.

Subprocess tests cover lifecycle and stale IDs, provider projections, plugin stdout isolation, reasoning and tool streams, usage, steering and cancellation, stop, persisted history after restart, EOF, `SIGTERM`, and blocked or broken stdout. Build with `make build`; test with `make test` and smoke-test the wheel outside the workspace.
