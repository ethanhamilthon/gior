# Keep the slash command picker available during an active turn

Status: implemented.

## Problem

Typing `/` at the start of the TUI input opens the command picker when idle, but not while the agent is working. `AgentApp.slash_open()` currently ties picker visibility and keyboard handling to `turn_active()`, even though `submit()` already checks which commands are safe to run during a turn.

## Expected behavior

- Open the picker for the same slash-prefixed input as in idle mode, including while a prompt submission is pending or the session is busy. Filtering, arrow navigation, Tab completion, and Enter selection should behave as they do when idle. Modal prompts keep keyboard priority.
- Keep the existing `ALLOWED_WHILE_BUSY` policy. An allowed command still runs; selecting a blocked command shows the existing unavailable-during-a-turn message, keeps the draft, and does not send a steering message. Do not broaden command permissions as part of this fix.
- `Esc` closes the picker without stopping the agent. With the picker closed and no modal prompt active, `Esc` still stops a busy session. Ordinary steering input and absolute paths that are not recognized as commands keep their existing submission behavior.

## Acceptance criteria

- Add TUI regression tests for opening and navigating the picker during an active turn and while submission is pending, dismissing it with `Esc` without calling stop, and stopping with `Esc` after dismissal.
- Verify Enter on an allowed command and on a blocked command, plus ordinary steering while busy and idle picker behavior.

This is a `giortui` input and rendering fix. No plugin API, RPC, or `giorlib` changes are needed.
