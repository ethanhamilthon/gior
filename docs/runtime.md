# Giorlib runtime contract

Use `async with Giorlib(cwd=None, db_path=…, plugins_file=None)`
on one asyncio loop. `cwd` is the default for new sessions; the saved directory
is used by the agent and REPL without changing the client's process directory.
`db_path` defaults to `GIOR_DB` or `$GIOR_HOME/gior.db` (`~/.gior/gior.db` by
default). Plugins load only when `plugins_file` is set. By default they require
explicit enablement; `default_plugins=(...)` supplies entry-point IDs enabled
unless overridden in that file.

## Sessions and providers

- `await g.session.list(cwd=None, *, limit=20, resumable_from=None)` lists
  sessions. `limit=None` removes the limit; `resumable_from` excludes the given
  session and filters out empty histories.
- `await g.session.new(cwd=None, *, inherit=None)` returns a session ID. `inherit`
  copies provider, model and effort, not history.
- `await g.session.get(id)` returns a detached `SessionSnapshot` without
  activating the session or publishing events. An unknown ID raises `KeyError`.
- `await g.start(id, *, reason=None)` activates a session. `g.active` refers to
  it. Only one may be active, and switching is allowed only when idle. Optional
  `reason="new"` or `"resume"` selects a plugin lifecycle event. Each new
  activation starts a fresh Python worker.
- `g.provider.list()`, `get(name)`, `save(Provider(...))`, and `delete(name)` are
  synchronous. `await g.provider.models(provider)` queries the provider. Use
  `proto="chat"` or `"responses"`; prefer a reference like `key="$ENV_VAR"`
  to a literal key stored in SQLite. A missing explicit reference is an error.
  An empty key sends no credentials unless you set an explicit header. The TUI
  configures providers through `/connect`; SDK environment defaults are not used.
- While idle, use `await active.set_provider(name)`, `active.set_model(model)`,
  `active.set_effort(effort)`, and `active.rename(title)`. `active.check_ready()`
  returns `None` if a model and an existing provider are selected, otherwise an
  error string; it does not test connectivity. `info`, `usage`, `provider`,
  `busy`, and `stopping` expose runtime state.

## Process shutdown limitations

Gior uses process groups for orderly cleanup, with no supervisor or daemon.
REPL shutdown closes local read endpoints without waiting for inherited output
pipes. Detached subprocesses can survive, and there is no cleanup guarantee
when Gior is killed with `SIGKILL`. Plugins run in the host process; blocking
plugin code may prevent the orderly shutdown budget from being enforced.
CLI shutdown reports incomplete managed cleanup as an error rather than
acknowledging success. If a background group can no longer be tied to a known
process identity, Gior leaves it alone and reports unverified cleanup instead
of signalling a group based on its numeric ID alone. Embedded Giorlib does not
change signal handlers.

## Submitting input

`await g.prompt(message)` accepts one non-blank `str` or `UserMessage(text=...)`.
It returns the **message ID after committing the input and enqueueing
`user.message`**. This acknowledges local acceptance, not model delivery or
turn completion. A later model error does not revoke it.

During a turn, input waits for the next request boundary, after the current
batch of tools. If there is no next request, unapplied input raises
`PromptNotAccepted` and is not carried into another turn. Cancelling before
acceptance withdraws the input. Cancelling after acceptance does not delete
it or interrupt the turn.

`active.stop()` cancels a pending model request, stream read, or retry wait.
It clears the REPL after interrupting Python; previously completed effects are
not rolled back. Use `turn.finished` for the outcome.

Turns have no step limit. A model step can make up to three request attempts
for transient errors before any model output is visible. There are no automatic
retries once text, reasoning, or tool arguments have been streamed.
`await active.close()` interrupts remaining execution, releases the REPL and
closes the stream. Older clients must replace `prompt([text])` with
`prompt(text)` and move turn completion handling to the event stream.

## Event stream

`await active.event()` returns the **next** event in order. Use one concurrent
consumer. Buffered events remain available; between turns the call waits.
After close and drain it returns `None`. Each event has `kind`, `seq` (increasing
across the activation), `session_id`, `turn_id`, `step_id` (where applicable),
and `data`.

| `kind` | `data` |
| --- | --- |
| `turn.started` | `cwd`, `model` |
| `user.message` | `message_id`, `text`, `steering`; published after persistence |
| `step.started` | Empty; reset transient step UI |
| `reasoning.delta` | `text` |
| `agent.delta` / `agent.message` | `message_id`, `text`; append deltas, replace with full message |
| `call.args` | `index`, `tool`, `arguments`; streamed argument snapshot, before execution |
| `step.finished` | `calls`; model streaming has ended, tools may still run |
| `step.committed` | `status`; the step and its available outputs are saved |
| `call.started` | `call_id`, `tool`, `arguments` |
| `call.fn` | `call_id`, `name`, `argument`; once per invocation of a public host function, including repeats. Argument is a short preview, not a full trace or a success signal |
| `call.output` | `call_id`, `text`; cumulative output snapshot, not a delta |
| `call.finished` | `call_id`, `tool`, `text`, `failed`, `exit`, `calls`, `edit_files`, `elapsed`, `thought`, `size`, `line_changes` (operation → `[removed, added]` pair) |
| `usage.updated` | `usage`; detached session totals |
| `status.changed` / `note` | `text`; notes also have `error` |
| `turn.finished` | `status` (`completed`, `stopped`, `failed`), `error`, `elapsed`, `steps`, `gap`. The saved transcript can be read after this event |

`turn.finished.steps` counts model steps, not tool calls. This stream is
independent of the [plugin API](plugins.md).

## Saved history and resume

`SessionSnapshot` exposes `info`, `steps`, and aggregate `usage`. `transcript`
is a flat view with `role`, `content`, `message_id`, and applicable tool and
attachment fields. `activity` is a flat view anchored to transcript positions.
Neither is a separate stored copy.

- `Step.type` is the trigger: `user` for a new turn, `steer` for accepted input
  during a turn, `output` for continuation after tools, `image` reserved for a
  standalone image, and `legacy` for imported history with unknown boundaries.
  `prompt()` currently accepts text only.
- A step groups one model request and the tools it produces. Its ordered
  `messages` can be `user`, `agent`, `call`, `output`, `image`, or `reasoning`
  (reserved for saved reasoning). `agent_messages`, `calls`, `outputs`, and
  `reasoning` filter the same list. `call_id` links tool inputs to outputs.
  Continuation steps do not duplicate previous outputs.
- A step is `running` while executing and is saved as `completed`, `stopped`,
  or `failed` at the end. An unfinished step from a previous activation is read
  as `interrupted`. Steps from the same turn share a `turn_id`; the last step
  stores a `summary` activity with the turn outcome when available.
- Step usage contains optional provider counters and request timings. Session
  usage aggregates known samples and keeps the historical aggregate for old
  sessions. Activities contain compact summaries, not model context. New call
  summaries aggregate the calls of a step and omit function argument previews
  and edited file paths.
- Accepted input and conversation records persist. Streaming deltas, pending
  input, REPL state and UI drafts do not. Image references point to existing
  files; missing or invalid files are skipped on resume. `view(path, compress="auto")`
  preserves in-bounds originals. Attachments are limited to 3 MiB (before base64)
  and a 2,800-pixel longest side. `"x2"` and `"x4"` request downscaling before
  those caps; the chosen mode is reapplied on resume. Animated sources are
  only accepted when unchanged. Source reads and decoded pixel counts have
  separate limits.
- Resume rebuilds model context without restarting requests or re-running tools.
  Interrupted work and unpaired calls remain visible in history, but unpaired
  calls are not sent to the model. Private adapter data is not public history
  and is replayed only for a compatible origin. Old history is migrated as
  `legacy` without guessing request boundaries.

`Message.payload` uses `content` for text (`agent` may be `None`),
`call_id`, `name`, and serialized `arguments` for `call`, `call_id` and text
`content` for `output`, and `path` plus the associated `call_id` for current
`image` records, with optional `compress`. The flat transcript groups calls into `assistant.tool_calls`
and images into `tool.image_paths`; use `steps` to read individual records.

Import client types from `giorlib`, including `SessionUsage`, `Step`, `StepUsage`,
`Message`, and `Activity`. Shared configuration exports include `EFFORTS`,
`GIOR_HOME`, `PLUGIN_PACKAGES`, `VIEW_MAX_BYTES`, and `configure_metrics(path)`.
SQLite schema, stores, agents, and provider adapters are implementation details.
