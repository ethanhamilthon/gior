# Unversioned decorator plugin API and REPL functions

Status: implemented. See the [plugin guide](../../docs/plugins.md). Verified with `make test` and local wheel and source-distribution smoke checks.

## Goal

Replace the versioned plugin APIs with a single decorator-based API. Let enabled plugins expose ordinary Python functions inside Gior's REPL. Keep one model-facing tool (`python`). Gior provides registration and dispatch, not service integrations or automatic prompt text.

## Architecture

- `giorlib.plugins.api` is the public Python module plugin authors import. It exports decorators and callback types such as `Event` and `PromptContext`. It does not read settings, discover packages, or dispatch callbacks.
- The Giorlib loader reads the runtime's `plugins.toml` and resolves enabled IDs against package entry-point metadata. `gior install` installs packages and updates enablement; it does not import or run plugin modules.
- On runtime startup the loader imports each enabled module normally, collects its decorated functions, validates them, and binds a read-only snapshot of the entry's config to those callbacks. It then publishes the complete registration to that runtime's plugin registry. Do not bind config at module import time, store it in module globals, or reload modules to apply another runtime's settings.
- Python may reuse the same imported module across runtimes, including a module previously imported outside Gior. Only declaration metadata is shared. Config bindings and registrations belong to the loading runtime and plugin ID. Different runtimes can use the same module with different configs. Two IDs in one runtime can bind separate configs to the same event and hook code, but REPL names must still be unique within that runtime.
- Event callbacks run in the host's background tasks, the prompt hook runs during prompt composition, and the file picker hook runs off the event loop when the TUI opens the picker. The REPL worker receives only registered names and uses the host bridge for calls; it does not import plugin modules or receive config through the bridge.

## Public API

Use module-level decorators from `giorlib.plugins.api` as the only public registration API. Discover and enable plugins only through the `gior.plugins` entry-point group. An entry point targets a module, not a factory or attribute. There is no `create()`, public builder, or public descriptor to return. Keep existing `plugins.toml` IDs and configuration. Gior binds a read-only view of each plugin's configured options (empty when absent) to every callback as its first positional argument.

```python
from pathlib import Path

from giorlib.plugins.api import Event, PromptContext, filepick, on, repl_function, system_prompt


@on("session.activated")
async def session_start(config, event: Event) -> None:
    pass


@repl_function("lookup_term")
async def lookup_term(config, /, term: str) -> str | None:
    return config.get("glossary", {}).get(term)


@system_prompt
async def describe(config, ctx: PromptContext) -> str | None:
    return "`lookup_term(term)` returns a team glossary definition or None."


@filepick
def files(config) -> dict[str, str]:
    if not (path := config.get("handbook")):
        return {}
    handbook = Path(path).expanduser().resolve()
    return {"Handbook": str(handbook)} if handbook.is_file() else {}
```

- `@on(kind)` marks an async handler `(config, event)`. One function may subscribe to several kinds by stacking decorators. Unknown kinds and duplicate registrations for a kind are errors.
- `@system_prompt` marks one async hook `(config, ctx)`; `@filepick` marks one synchronous hook `(config)`. Preserve existing hook behavior. More than one of either hook is an error.
- `@repl_function(name)` marks an async callback `(config, /, *args, **kwargs)` under an explicit REPL name. Duplicate names are errors. The injected config parameter must be positional-only and is not part of the model-facing call.
- Decorators attach metadata and return the original functions. They do not subscribe to events or mutate a shared registry at import time. After importing an enabled entry-point module, the loader collects decorated top-level functions defined in that module, not imported helpers. It validates and binds them before publishing any registrations. Descriptors and definition records are internal implementation details.

REPL callbacks run on the host event loop and must not block it. They receive the host-bound config followed by the supplied arguments; they get no implicit session argument. Config is not serialized to the worker and the model cannot replace the injected argument. The REPL wrapper is synchronous: `definition = lookup_term("RFC")` returns a string or `None`, not a coroutine.

Registration never generates prompt text, schemas for the model, or additional model-facing tools. A plugin may document its functions via its existing `system_prompt` hook or leave them undocumented.

## Remove versioned paths

```toml
[project.entry-points."gior.plugins"]
team_docs = "gior_team_docs"
```

- Remove discovery and install-time enablement of `gior.plugins.v1` and `gior.plugins.v2`. Remove the old v1 event model and dispatch path, the `giorlib.plugins.api_v2` module, and the legacy TUI import shim `gior.plugins.api`. Do not keep aliases, fallback discovery, or legacy event translation.
- Preserve the current dotted event names, payloads, and session handles from the runtime plugin API. This does not change the runtime client event stream or RPC protocol.
- This is a breaking change for existing plugins. To migrate, change the package entry-point group and target, move callbacks to module scope, and add the leading `config` parameter and decorators. Plugins that use legacy event names must also move to the corresponding runtime events. With the same entry-point ID, existing `plugins.toml` settings continue to apply after upgrading the package.

## Registration and dispatch

- Register definitions at plugin load, before the first worker starts. Names must be valid Python identifiers, non-keywords, and not shadow Python builtins, built-in Gior helpers, or already registered plugin functions. On invalid or duplicate definitions, reject that plugin atomically and log the plugin ID and offending name; do not replace any existing binding. Use deterministic plugin load order.
- Initialize each worker with the registered names and bind synchronous wrappers in its globals. Reinstall them on worker restart/reset and session activation. Normal Python rebinding in a worker is allowed and does not change the host registry.
- Use a dedicated framed request/reply channel separate from tool stdout and existing event/output streams. Dispatch only registered names from the current worker while its Python call is in flight. Correlate replies with request IDs bound to that worker/call. For the first version, allow one in-flight plugin invocation per worker and calls from the REPL execution thread only.
- Accept JSON values only: null, booleans, finite numbers, strings, arrays, and objects with string keys. Transmit an args array and a kwargs object. Validate inputs and results; enforce frame size limits in both directions. Do not use pickle, transmit Python objects or exception instances, or allow import paths in requests.
- Expose `PluginFunctionError` in the worker for invalid inputs/results, transport failures, callback errors and timeouts. Give a short diagnostic with the function name and error category; do not relay host tracebacks, raw exception messages, or secrets into the model context.
- Apply a bounded deadline per invocation. Stop, worker exit, session deactivation, or shutdown cancels the associated host task and unblocks or tears down the worker. Ignore late results; a restarted or replacement worker must never receive an old reply. Cancellation cannot undo side effects or forcibly stop plugin code that blocks or suppresses cancellation.

## Scope

No bundled search plugin, automatic prompt documentation, live session injection, streaming callback results, or new plugin event kinds. Work in Giorlib so TUI, RPC and embedded hosts share behavior. Plugins remain trusted host code; the transport is not a security sandbox.

## Verification

- Test a plugin with a callback and prompt hook together, and a callback without a hook. Verify no implicit docs and exactly one model-facing tool.
- Test positional/keyword args, nested results, multiple sequential calls, invalid and conflicting names, non-JSON values, oversized frames, and sanitized callback failures.
- Exercise timeout, Stop during an awaited callback, worker death/reset, session switch and shutdown. Verify late replies are discarded and subsequent workers can use the registered functions.
- Test decorator identity, stacked subscriptions, duplicate registrations, and unknown events. Verify discovery only collects locally defined top-level functions, rejects factory targets, and binds the correct config to all four callback types, including when the module was already imported and when two independent Giorlib runtimes load it with different configs. Also verify separate bindings for two IDs targeting the same event/hook module and normal rejection of duplicate REPL names in a single runtime. Verify the REPL cannot override the injected config.
- Migrate all bundled plugins (`gior-herdr`, `gior-local`, `gior-skills`), installer and release checks, and plugin test fixtures to the new group and API. Verify discovery, `gior install` enablement, and unchanged config IDs with the new group; verify old groups are neither loaded nor auto-enabled.
- Document the decorator API, breaking migration, REPL call syntax, data limits, and cancellation in `docs/plugins.md`.
