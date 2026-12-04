# Client protocol

Both clients create `tuse_core::Core` with `CoreOptions { mode, db, config, load }`
and connect through `Core::serve(requests, events)`. There is no `start` request.
`load` contains Lua source; `--load PATH` reads it from a file.

## Commands

Send `command` with `name`, `action` and optional `value`. Rust requests also carry
an `id`; in JSON-RPC use the outer request ID. `Event::Result` becomes the actual
JSON-RPC response (not an acknowledgment followed by an event).

| Name | Action | Value | Result |
| --- | --- | --- | --- |
| `commands`, `completes` | `list` | — | Commands or snippets |
| `resume` | `list` / `open` | — / `{"id":42}` | Saved sessions in this directory / null |
| `model` | `list` / `set` | — / `{provider?, model?, effort?}` | Models / null after applying the change |
| `provider` | `list` | — | Public metadata (no keys or headers) |
| `provider` | `create`, `update`, `remove` | `{name, base_url?, api_key?, protocol?, headers?}` | Confirmation text |
| `new`, `reload`, custom command name | `run` | Optional custom command argument | null |

```json
{"jsonrpc":"2.0","id":7,"method":"command","params":{"name":"resume","action":"list"}}
{"jsonrpc":"2.0","id":7,"result":[{"id":42,"title":"Review CLI","updated_at":"2026-01-01 12:00:00"}]}
```

## Other requests and events

- `prompt {text}` submits once. Busy prompts enter one FIFO; they are applied before
  the next model request, after any tool calls. `cancel` stops the turn. `done.pending`
  returns unapplied prompts on interruption or error; the core does not retry them.
- `draft {text}` synchronizes editor text with `t.input`; it does not change submitted prompts.
- Answer Lua `pick` and `ask` events with the matching method and `{id,value}` in `params`
  (the dialog ID). Null dismisses; `close {id}` closes an obsolete dialog.
  Client-owned pickers and forms submit the final command, not UI steps.
- RPC requests other than commands get a null acknowledgment if they carry an ID.
  Notifications (no ID) do not receive responses.
- `client` delivers complete settings at startup, reload and on later changes.
  `session` resets the client's view; `model` carries the current selection.
  `client_action` is a Lua-triggered UI action, not a command response.
- Chat `event` notifications have `params` like `{"type":"message","message":{"type":"agent_delta","value":"Hi"}}`.
  User text, thinking, tools and usage share this envelope. Each completed provider request
  with usage contributes one persisted record, replayed on resume. Do not sum cumulative
  stream snapshots or treat an absent report as zero.
- `/context`, `/quit` and `@files` belong to the TUI. For `/context`, reset on `session`, sum
  usage messages and use the last reported total as the context estimate.
