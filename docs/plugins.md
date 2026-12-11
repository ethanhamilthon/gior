# Gior plugins

Install a plugin from a package registry, GitHub, Git, or a local directory:

```sh
gior install gior-example
gior install --index-url https://packages.example.org/simple gior-example
gior install https://github.com/ORG/gior-example
gior install 'git+https://github.com/ORG/gior-example.git@v0.1.0'
gior install ~/projects/gior-example
```

`gior install` uses `uv` if available, otherwise `pip`. It installs to
`$GIOR_HOME/plugin-packages` without changing Gior's own environment. Packages
installed directly into Gior's Python environment are also discovered, but not
enabled automatically. `gior install` enables Gior entry points from packages
installed or refreshed by the command, preserving explicit `enabled = false`
settings. Use `gior install --no-enable PACKAGE` to leave plugin settings
unchanged. Restart Gior to load the plugins. Only install packages you trust:
plugins run trusted Python code, and package builds may execute code even when
activation is skipped.

For development, use `make dev ARGS='install PACKAGE'`. This targets
`./.gior/plugin-packages` and uses `./.gior/plugins.toml` for enablement.
Bundled workspace plugins are enabled by default in dev. Set `enabled = false`
under `[plugins.<id>]` in the dev config to disable any plugin.

The package's `pyproject.toml` declares its entry point:

```toml
[project.entry-points."gior.plugins"]
example = "gior_example"
```

Set enablement and plugin options in `$GIOR_HOME/plugins.toml` (default
`~/.gior/plugins.toml`):

```toml
[plugins.example]
enabled = true

[plugins.example.config]
label = "Example"
```

The entry point targets a module, not a factory. At startup Gior imports only
enabled modules and collects their decorated top-level functions. There is no
`create()` function or public builder. The decorators mark functions; the
loader registers them for its runtime. Every callback receives a read-only
snapshot of the plugin's options as its first argument. Tables are read-only
mappings and TOML arrays are exposed as tuples.

```python
from pathlib import Path

from giorlib.plugins.api import Event, PromptContext, filepick, on, repl_function, system_prompt


@on("session.activated")
async def activated(config, event: Event) -> None:
    # Update a status integration, for example.
    pass


@system_prompt
async def describe(config, ctx: PromptContext) -> str:
    return "`lookup_term(term)` returns a glossary entry or None."


@filepick
def files(config) -> dict[str, str]:
    if path := config.get("handbook"):
        return {"Handbook": str(Path(path).expanduser().resolve())}
    return {}


@repl_function("lookup_term")
async def lookup_term(config, /, term: str) -> str | None:
    return config.get("glossary", {}).get(term)
```

## Events and the active session

| Events | Meaning |
| --- | --- |
| `app.started`, `app.quit` | Runtime startup and orderly shutdown. |
| `session.activated`, `session.deactivated`, `session.renamed` | Session activation, retirement, and title changes. |
| `turn.started`, `turn.finished` | Turn boundaries, including failed and stopped turns. |
| `user.message`, `agent.message` | Persisted user input or full agent text; agent text can be intermediate. |
| `step.started`, `step.finished`, `step.committed` | Model request, end of streaming, and persistence of the step. |
| `call.started`, `call.fn`, `call.finished` | Tool activity, including individual REPL helper calls. |
| `usage.updated`, `status.changed`, `note` | Usage, agent status, and diagnostics. |

Subscribe to several distinct events by stacking `@on(...)` decorators. Each
event exposes `kind`, `data`, `session_id`, `turn_id`, `step_id`, `seq`, and
`session` when applicable. See the [runtime event payloads](runtime.md#event-stream).
Handlers receive their own copies of events in the background and do not
consume the runtime client's stream. Their completion order is not guaranteed.
Streaming deltas are not sent to plugins. Use `turn.finished` to detect the
end of a turn; don't use `agent.message` for this.

`event.session` identifies the activation that emitted the event. `state()`
returns a detached snapshot with metadata, usage, and busy/stopping flags, not
provider credentials. `await session.prompt(message)` starts a turn only
while the activation is current and idle, and returns the committed input
message ID. Catch `SessionInactive` for stale handles and `PromptNotAccepted`
for busy, not-ready, or changing sessions. Plugin prompts never steer a turn
and generate normal events, so do not submit recursively in your handlers.
App-wide events have no session handle.

## Optional hooks

- `@system_prompt`: Gior collects nonblank sections once per turn in plugin ID
  order, with a two-second timeout per hook. `ctx` exposes `cwd`, `session_id`,
  and the detached `session_state`, not a live handle. Prompt sections **are
  sent to the model provider**.
- `@filepick`: Return display labels mapped to absolute local paths. The TUI
  runs the hook off the event loop on opening the `@` picker. It does not read
  or attach file contents. The model sees a path only if the user selects it
  and sends their draft.
- `@repl_function(name)`: A registered async callback runs in the Gior host,
  while `lookup_term("RFC")` is a regular synchronous call inside `python`.
  Declare the injected `config` parameter before `/`. The worker receives
  only the function names; it does not get config. Arguments and results must
  be JSON values (finite numbers and string-keyed objects), with a 1 MiB frame
  limit in each direction and a 30-second deadline per call. Callback errors,
  invalid values, and timeouts raise `PluginFunctionError` in the REPL. Stop
  cancels the host task; it cannot undo completed side effects or forcibly
  stop noncooperative plugin code. Names cannot collide with built-ins or
  other registered functions. Tell the model how to call a function via
  `@system_prompt` if desired; registration adds no prompt text.

Async callbacks must not block the host event loop. Plugins are trusted Python
code, not sandboxed. Constructing `Giorlib(...)` in a plugin creates a separate
runtime, not a connection to the TUI's session.

`gior-local` contributes the current session directory's `AGENTS.md`.
`gior-skills` contributes metadata from `~/.agents/skills/*/SKILL.md` and adds
`skill:<name>` shortcuts to the `@` picker. `gior-herdr` reports activity and
session metadata to Herdr when running in a Herdr pane.

## Migrating old plugins

The old `gior.plugins.v1` and `gior.plugins.v2` entry-point groups are no
longer discovered or auto-enabled. Use `gior.plugins` with a module-only
entry point, import from `giorlib.plugins.api`, move callbacks to module scope,
and add the decorators and leading `config` argument. Use dotted runtime event
names instead of legacy names such as `start` and `quit`. Keeping the same
entry-point ID preserves the existing `plugins.toml` settings after upgrade.
