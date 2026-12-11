# Gior process lifecycle and orderly shutdown

Status: implemented and verified on macOS and Debian 12 (Linux arm64).

Implemented: shared CLI retirement deadline and signal routing; process-group
cleanup for the REPL and bundled helpers; launch gating for shell/grep; detached
pipe handling; non-regular prompt input rejection; and installer timeout.

Verified on macOS: idle and busy TUI quit/signals in a PTY, a second termination
signal, installer terminal Ctrl+C with a build child, RPC incomplete-cleanup
reply, activation cancellation and shutdown during replacement, background
shell groups, detached output, and managed helper success/timeout/cancellation.

Synchronous command children are kept unreaped until group cleanup or a
background-group handoff. After handoff, a matching member start identity is
required rather than trusting a numeric PGID; a stale record fails closed.
This is a conservative check, not a kernel-held group handle after handoff.

Verification: the full 94-test suite passed on both platforms. The `v0.0.1`
release build and clean-environment artifact smoke tests also passed on Linux.

## Decision and scope

- One Gior application process per instance; no supervisor, daemon, or plugin
  workers. Keep the existing Python REPL child per activation and command subprocesses.
- Plugins v1/v2 remain trusted Python code in the host process. Keep the existing
  hook APIs, exception handling, and caller-side time budgets (two seconds for
  prompt/file-pick hooks). A timed-out or cancelled handler is not necessarily
  stopped. Blocking imports, factories, hooks, and filesystem calls can still
  block Gior or prevent a shutdown deadline from being enforced. Do not try to
  forcibly stop Python threads; document this limit and recommend trusted plugins.
- Cover orderly shutdown and interruption on macOS and Linux for processes or
  groups launched and owned by Gior. No cleanup guarantee after `SIGKILL` or
  host failure, no cgroup or strict descendant containment, and no tracking or
  killing of detached descendants or arbitrary plugin-owned processes. Detached
  processes may survive, but their inherited output pipes must not hold up close.
- Do not signal the foreground group, unrelated jobs, other Gior instances, or
  pre-existing services such as the Herdr daemon. Dev and benchmark launchers
  are out of scope.

## 1. Managed process cleanup

- Reuse a small in-process cleanup primitive for the REPL and managed helpers:
  stop accepting work, send `TERM`, escalate to `KILL` within the remaining
  deadline, reap direct children, and verify that managed groups are no longer
  live. Track pipe drains separately from exit and close parent-side I/O within
  the deadline. Try all owners even if one fails; distinguish confirmed
  survivors from unverified cleanup. Do not log command arguments or secrets.
- Scope ownership to the app, activation, invocation or installer as appropriate.
  Repeated/concurrent close must agree. Clean up a failed or cancelled activation
  attempt without invalidating the previous usable activation. Coordinate
  ordinary cancellation with launch so it cannot lose a newly started child;
  if ownership cannot be established, report incomplete cleanup rather than
  claiming success. Do not signal stale PID/PGID records after identifier reuse.
- Keep same-group `sh()` background jobs owned until activation close/reset,
  even when the leader returned and all streams reached EOF. On interruption
  or timeout clean up the invocation group and restore REPL usability. Preserve
  existing `sh()` and `grep()` timeout semantics. Helpers with no background-job
  contract close their scope at invocation end.
- Cover clipboard commands (two-second command timeout) and the bundled Herdr
  CLI (one-second command timeout, bounded stderr, best-effort pane release).
  Cover `gior install` and same-group build children on success, failure,
  timeout and interrupt; preserve terminal I/O, default to a 15-minute timeout
  with `--timeout SECONDS`, and change plugin enablement only after successful
  install and cleanup.

## 2. Orderly shutdown policy

- Route TUI quit/input loss, RPC `rpc.shutdown`/EOF/write failure, CLI
  `SIGINT`/`SIGTERM`/`SIGHUP`, and fatal CLI errors through the same retirement
  policy. Keep raw-mode `Ctrl+C` editing behavior. Install CLI signal handlers
  before launching work and restore them on return. A second termination signal
  skips the grace phase. Embedded `Giorlib` never installs process-wide signal
  handlers or terminates the host; it reports close failures to its caller.
- Retire input first, allow up to 500 ms for cooperative turn stop, then close
  managed work. Use one monotonic five-second outer deadline for controlled CLI
  teardown (not a fresh timeout per operation). Do not indefinitely wait on
  cancelled tasks, locks, redraw, or I/O. This is not a hard deadline when
  in-process plugin code blocks execution. Preserve store and terminal cleanup
  on the orderly path.
- Emit `session.deactivated` before `app.quit`, with `app.quit` at most once;
  give cooperative quit handlers a best-effort window up to 500 ms inside the
  outer budget. Preserve final turn status and history where possible. Reuse the
  bounded process cleanup for reset, replacement, and tool interruption without
  retiring the app.
- Acknowledge `rpc.shutdown` only after successful managed cleanup; otherwise
  return `shutdown_incomplete` if writable, or report on stderr. CLI exits
  nonzero when cleanup fails or cannot be verified. Preserve RPC v1 framing.

## Acceptance

- Run on macOS and Linux using finite local fixtures and readiness handshakes.
  Exercise TUI quit and hangup in a PTY, RPC shutdown and transport loss, and
  signals with idle and busy REPLs. Check the exit result and the disappearance
  of the original managed children/groups; an unrelated sentinel must survive.
- Cover same-group background jobs that close all I/O, inherited pipes, ordinary
  cancellation during launch, repeat/concurrent close, failed replacement,
  reset, a busy session switch, a second signal, and unverified cleanup. Keep
  the detached stdout regression; it does not assert containment.
- Cover `grep()`, clipboard, Herdr and installer descendants on success,
  timeout and cancellation, and installer enablement only after clean success.
  Keep v1/v2 compatibility and the FIFO regressions. Document managed-group
  shutdown and the limitations for detached descendants, crash cleanup and
  uncooperative in-process plugins. Do not claim forced cancellation of plugins.
