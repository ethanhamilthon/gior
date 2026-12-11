# Give v2 plugin hooks access to the host's active session

Status: implemented.

## Goal

Let a plugin inspect or act on the same session that the host activated. Implement this in Giorlib so it works with the TUI, RPC, and embedded hosts. The plugin does not create a session, start another runtime, or consume the host's event queue. The host continues to choose which session to activate.

## Public hook API

- Add `session: PluginSession | None = None` to `giorlib.plugins.api_v2.Event`. Existing `async def handler(event: Event)` callbacks get it through the existing `handlers` mapping or a mapping returned by `create(config)`. No separate handler registration, client object, or new entry-point group. V1 is unchanged.
- For events bound to a session, `event.session` refers to the activation that emitted the event. Capture that identity at publication, not at background dispatch. App-wide events such as `app.started` and `app.quit` have `event.session is None`. `session.deactivated` still identifies the outgoing activation; its live operations are no longer available. Existing event fields and detached event data remain unchanged.
- `PluginSession.session_id` is the persisted session ID. The handle also carries the identity of that particular activation. `/new` can reuse an empty session ID and `/resume` can reopen it; neither makes an old handle valid again. A no-op start that returns the same activation does not invalidate its handles.
- `session.state()` returns a detached `PluginSessionState` with `info` (session metadata, including provider name but no credentials), `usage`, `busy`, and `stopping`. Already returned snapshots stay detached and readable after a switch. Do not expose raw `ActiveSession`, provider records, or the host's event queue.
- `await session.prompt(message)` accepts `str` or the existing `giorlib.UserMessage`. It starts a turn on that activation only when idle and returns the committed input message ID, not the model response. Use normal Giorlib validation, persistence, and events. Busy/stopping, not-ready, or a lifecycle transition in progress reject the request with `giorlib.PromptNotAccepted`; plugin prompts never become steering. Check the activation and idle state at acceptance, without yielding between the check and reserving the turn. A competing host submission or switch must not redirect a plugin prompt.
- Export `PluginSession`, `PluginSessionState`, and `SessionInactive` from `giorlib.plugins.api_v2`. A stale handle's `state()` and `prompt()` raise `SessionInactive` after deactivation or shutdown. A failed replacement that leaves the old activation in place does not invalidate its handle. Never expose a half-initialized replacement; `session.activated` is published after it is current.
- Add `session_state: PluginSessionState | None = None` to `PromptContext`, populated with a detached snapshot of the turn's activation for `system_prompt(ctx)`. The inline hook gets no live session handle; it must not submit another prompt from within a turn. Preserve its timeout and other existing behavior. `filepick()` stays unchanged and receives no live handle.
- Plugin prompts produce normal events, including back to the originating plugin. Document that handlers must not submit recursively in response to their own work. No session switching, provider management, stopping turns, or RPC changes in this spec.

## Using Giorlib directly

`giorlib` is already present in the host process. Plugins may import its public types and utilities directly (for example, `UserMessage` and `PromptNotAccepted`). A package that also runs independently can declare a compatible `giorlib` dependency; a plugin running inside Gior should use the host's compatible version, not load a second copy. `Giorlib(...)` constructs a separate runtime, not a connection to the TUI. Access to the host's live session comes from the event handle, not from importing or instantiating the library. This is an API boundary, not a sandbox for trusted plugins.

## Example: kickoff plugin

```toml
[project.entry-points."gior.plugins.v2"]
kickoff = "gior_kickoff:create"
```

```python
import logging

from giorlib import PromptNotAccepted, UserMessage
from giorlib.plugins.api_v2 import Event, Plugin, PromptContext, SessionInactive

log = logging.getLogger(__name__)


def create(config):
    async def on_activated(event: Event) -> None:
        if not config.get("auto_kickoff", False):
            return
        session = event.session
        if event.data.get("reason") != "new" or session is None:
            return

        try:
            message_id = await session.prompt(
                UserMessage(text="Suggest a short plan for getting started.")
            )
        except (SessionInactive, PromptNotAccepted) as exc:
            log.info("Kickoff skipped: %s", exc)
        else:
            log.info("Kickoff message accepted: %s", message_id)

    async def system_prompt(ctx: PromptContext) -> str | None:
        state = ctx.session_state
        if state is not None and state.info.effort == "low":
            return "Keep plans short and end with one concrete next step."
        return None

    return Plugin(
        handlers={"session.activated": on_activated},
        system_prompt=system_prompt,
    )
```

With `auto_kickoff = true` in `[plugins.kickoff.config]`, `/new` activates the session and the background handler can submit its kickoff message. The resulting turn invokes `system_prompt` as usual. The message and response appear in normal TUI delivery and session history. Startup and `/resume` do not trigger the example's kickoff.

## Acceptance

- Existing v1/v2 registration, handler signatures, events, and event delivery remain compatible. Test activation events through TUI `/new` and `/resume` and through an embedded Giorlib host. The example creates no extra runtime, session, or worker.
- Test delayed delivery across a switch, reactivation with the same ID, deactivation, failed replacement, and shutdown/reopen. A stale handle never affects the replacement. App-wide events have no handle.
- Test idle acceptance and normal commit acknowledgement/events, busy/stopping and unconfigured rejection, and races with a host prompt or switch. A rejected plugin prompt must not be committed or queued as steering.
- Test that `system_prompt` receives detached state for the turn's session without a live handle or provider credentials. Document the example, the difference between a live handle and a snapshot, and direct Giorlib imports in `docs/plugins.md`.
