# System prompt plugins

Status: implemented. See the [public plugin documentation](../../docs/plugins.md#optional-capabilities).

## Goal

Let enabled plugins append sections to the system prompt. Keep the base prompt and composition in `giorlib`, but move project instructions and skill discovery into separate bundled plugins. This works for every `Giorlib` client without TUI- or RPC-specific prompt logic.

## Plugin API

Extend `gior.plugins.v2` without changing its entry-point group. A `create(config)` factory may return a `giorlib.plugins.api_v2.Plugin` with optional `handlers` (the existing event-handler mapping, empty by default) and `system_prompt`. Existing v2 factories returning only a mapping and all v1 factories keep working unchanged. The same descriptor can expose the optional `filepick` capability described in [File picker and file references](file-picker.md).

```python
from giorlib.plugins.api_v2 import Plugin, PromptContext


def create(config):
    async def system_prompt(ctx: PromptContext) -> str | None:
        ...

    return Plugin(system_prompt=system_prompt)
```

`PromptContext` is immutable and exposes `cwd` and `session_id` for the active session. The hook does not receive the base prompt, other sections, or conversation history. It can only contribute text, not replace or reorder sections. It is an awaited hook, not an event subscription. Hooks must not block the asyncio loop; bundled hooks offload filesystem work.

## Composition and lifecycle

- Compose once per turn immediately before the first model request. Reuse the result for all model steps, steering, and retries in that turn. Re-run hooks on the next turn so file edits are picked up without restarting.
- Start with the base `giorlib` prompt. Invoke hooks in ascending plugin ID order, independent of discovery and TOML order. Strip surrounding whitespace from each returned section, skip `None` and blank sections, and separate sections with one blank line.
- Allow up to two seconds per hook. On timeout, exception, or invalid return type, skip the section and log the plugin ID and failure category without logging prompt text. Stopping the turn cancels prompt collection and prevents model dispatch; turn cancellation is not a plugin failure.
- Pass the composed text through the existing backend settings, so a changed prompt is not lost to backend reuse. Do not store contributed text in session history or publish it as an event. The model provider receives it as system prompt text.

## Bundled plugins

- **`gior-local`** (ID `local`): reads the UTF-8 `AGENTS.md` directly in the active session's `cwd`. No parent-directory search. Preserves the existing project-rules section; missing, unreadable, or blank files contribute nothing.
- **`gior-skills`** (ID `skills`): discovers `~/.agents/skills/*/SKILL.md` in sorted path order. Preserves the existing front-matter validation and contributes only skill names, descriptions, and paths. The agent reads the full skill on demand. Move the PyYAML dependency from `giorlib` to this package.

Both are bundled and [enabled by `make install`](bundled-plugins-on-install.md). `make dev` enables them via the existing workspace defaults; `enabled = false` overrides either default. Direct `Giorlib` use does not automatically enable them. There is no compatibility fallback or config migration: without the plugins, the core does not look for either source.

## Verification

- Existing v1 and v2 event-only plugins still load and receive events. A v2 plugin can provide both event handlers and a prompt hook.
- Verify stable section ordering, empty and invalid result handling, error and timeout isolation, and cancellation before any model request.
- Verify one collection per turn across multiple model steps and retries, and verify that edits and session switches affect the next turn.
- Verify each bundled plugin independently, and verify that neither source is included when both plugins are disabled.
- Update plugin API and CLI documentation with enablement and the fact that contributed text is sent to the model provider.
