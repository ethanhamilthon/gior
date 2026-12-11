# Plugin API v2: align hooks with the Giorlib runtime

Status: implemented. See also the [plugin docs](../../docs/plugins.md).

## Decision

Plugins subscribe to selected events using the same `kind` names and payloads as the public Giorlib runtime. For turn events, the source of truth is `ActiveSession`: publish from the same point that queues the event for `await active.event()`. Plugins receive a separate delivery; they never consume from that queue. There is no `Giorlib.event()` method, and this design does not add one.

Keep the runtime stream unchanged, including its streaming events and single-consumer contract. Plugin v2 exposes only the 13 runtime events below plus five lifecycle events. Publish lifecycle events from Giorlib's runtime and session code, not from TUI commands, so embedded clients get the same behavior.

## Runtime events available to plugins

| `kind` | `data` | Meaning |
| --- | --- | --- |
| `turn.started` | `cwd`, `model` | The runtime starts a turn. |
| `user.message` | `message_id`, `text`, `steering` | A user message was persisted. |
| `step.started` | — | A model step is starting. |
| `agent.message` | `message_id`, `text` | Full text of one agent message, possibly intermediate. |
| `step.finished` | `calls` | Model streaming for the step ended; tools may still be running. |
| `call.started` | `call_id`, `tool`, `arguments` | A tool invocation started. |
| `call.fn` | `call_id`, `name`, `argument` | A public host function was invoked inside the tool; repeated invocations emit separate events. `argument` is a preview. |
| `call.finished` | `call_id`, `tool`, `text`, `failed`, `exit`, `calls`, `edit_files`, `elapsed`, `thought`, `size`, `line_changes` | A tool invocation ended. |
| `step.committed` | `status` | The step and its available results were saved. |
| `usage.updated` | `usage` | Detached session usage totals. |
| `status.changed` | `text` | An agent status update was published. |
| `note` | `text`, `error` | A diagnostic note was published. |
| `turn.finished` | `status`, `error`, `elapsed`, `steps`, `gap` | The turn ended: `completed`, `stopped`, or `failed`, including turns without final text. |

Do not deliver `reasoning.delta`, `agent.delta`, `call.args`, or `call.output` to v2 plugins. `call.fn` is a discrete notification, not a streaming update. `agent.message` is not a turn boundary; use `turn.finished` to detect completion. See the [runtime contract](../../docs/runtime.md#event-stream) for payload semantics.

## Lifecycle events

| `kind` | Publication point | `data` |
| --- | --- | --- |
| `app.started` | Once per successful `Giorlib` context entry, after initialization and plugin loading. No active session is required. | `cwd` (Giorlib's default working directory) |
| `session.activated` | After the session is ready and assigned to `g.active`. | `reason` (`start`, `new`, `resume`), `title` (nullable), `cwd` (session working directory) |
| `session.deactivated` | After the outgoing active session closes. | `reason` (`new`, `resume`, `close`, `exit`) |
| `session.renamed` | After the changed title is saved, including automatic naming from the first message. | `title` |
| `app.quit` | On context exit, after deactivating the active session if present and before shutting down plugin delivery. | — |

- On a switch, publish `session.deactivated` with the outgoing ID, then `session.activated` with the incoming ID. The deactivation reason is the switch reason (`new` or `resume`). An explicit `active.close()` uses `close`; context exit uses `exit` and does not deactivate an already closed session again.
- Use the explicit `Giorlib.start(..., reason=...)` when supplied. Otherwise use `start` if no session is active and `resume` when switching from another active session. A no-op `start()` on the same active session without an explicit reason emits nothing.
- `g.session.new()` only creates a record; it does not emit a lifecycle event. Publishing `session.activated` with `reason="new"` describes the successful activation requested by `/new`, even if it reuses an empty session.
- Cancelled or invalid resume requests emit neither switch event. Failure while preparing the incoming session must not deactivate the current session or publish an activation. A rename to the current title emits nothing.
- `app.*` refers to the lifetime of a `Giorlib` instance's open context, not to UI construction or a process signal. `app.quit` is best-effort on orderly shutdown; it is not guaranteed on abrupt process termination.

## Plugin contract and delivery

- Discover v2 plugins under `gior.plugins.v2`. Keep `plugins.toml` enablement and the `create(config)` factory with a mapping of `kind` to async handler. Preserve the [v1 API](../../docs/plugins.md) for existing plugins; do not rename v1 hooks in place.
- Each v2 event exposes `kind`, `data`, `session_id`, `turn_id`, `step_id`, and `seq`. Runtime events preserve all values from `active.event()`; `seq` is scoped to the activation and may have gaps because streaming events are filtered out. Lifecycle events have no runtime `seq`, `turn_id`, or `step_id`, and `app.*` has no `session_id`; represent unavailable fields as `None`.
- Keep payload shape and values identical to the runtime event, but isolate mutable payloads from the runtime consumer and other handlers. The table above describes publication order, not async handler completion order. Plugin handlers run in the background; failures must not stop Gior or consume events from its runtime stream.

## First consumer: Herdr

Move the bundled integration to v2. Use `session.activated` to set the active session and report idle, `turn.started` to report working, `turn.finished` to return to idle on any outcome, `session.renamed` to update metadata, and `app.quit` to release the pane once. `call.started` / `call.finished` can still refine the working label without changing turn boundaries. Ensure stale reports cannot overwrite newer pane state when handlers overlap.

## Acceptance checks

- A v2 plugin and a client reading `active.event()` receive matching kinds and payloads for subscribed runtime events. Streaming-only events still reach the client and never reach v2 handlers.
- Success, failure, interruption, and a turn without final text all clear Herdr's working status via `turn.finished`.
- Check lifecycle order and IDs on initial activation, `/new`, `/resume`, explicit session close, and context exit with or without an active session. Invalid or cancelled resume and unchanged titles emit no corresponding lifecycle events.
- Existing v1 plugins still load and receive their original names and payloads.
