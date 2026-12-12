# Giorlib design

Status: Implemented and verified locally with protocol fixtures.

Go module: `github.com/ethanhamilthon/gior`.

## Decisions

- Fresh Go monorepo: giorlib, giorclient and plugins. No legacy compatibility or migration. Binary: gior. Default home: ~/.gior. SQLite for persistence.
- One giorlib instance owns exactly one session and one agent loop. Keep state and lifecycle private. No activation registry, public turn/step hierarchy, generic event bus or speculative layers. Clients use only the public API.
- Preserve a persistent Lua REPL as the single model tool. Built-ins: read, write, edit, sh, grep, view and docs only. Plugins and REPL run with host permissions, without sandboxing.
- Preserve plugin capabilities: lifecycle events, session snapshot, system prompt sections, picker entries, REPL function registration, logging and home. Keep the API consistent and extensible without adding hooks yet.
- Embed native Lua 5.4 via cgo. Keep VM-specific types private; share conversion and host bindings where useful. Avoid a general scripting framework.
- RPC maps public methods and events directly, adding only transport and serialization. TUI is replaceable; use Bubble Tea if simpler. Prefer plugins, then client code, then core changes.

## Public lifecycle

    agent, events, err := giorlib.Start(ctx, opts)

Start returns a small control handle and a single ordered read-only event channel. No Open or Activate. Empty session ID creates a session; an ID resumes it. Prompt submits input, Stop interrupts current work, Close ends the session runtime and closes the stream. Keep the stream alive between prompts. Cancellation must unblock event delivery. Switch sessions by closing and starting again. Keep offline session listing and provider configuration available without starting the agent.

Preserve steering: queue prompts received during a turn and incorporate them before the next model request. Expose session listing, saved session lookup, provider management, plugin discovery and other operations independent of a running session without requiring Start.

## First milestone

Test Start, steering, events and cancellation end to end with a fake model and native Lua 5.4.

Deliver Go monorepo, three streaming protocols, Bubble Tea, RPC, official plugins, README and make install/loc. Verify with isolated home.

## Verification

Race tests, vet, static Lua build, isolated make install, RPC startup and shutdown, plugin discovery, make loc. Each protocol exercised against a local SSE fixture including a tool round trip. No live provider credentials used.
