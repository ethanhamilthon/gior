# AGENTS.md

Project rules:
- Everything in the project is English: UI, docs, specs, everything. Talk to the user in their language.
- Keep the core small. A new idea goes into a plugin first; if that is impossible, into a client
  (TUI/RPC); only then propose a core change.
- Read-only by default, specs first, change code only after user gives a permission

Packages:
- `giorlib` — core library: agent loop, providers/api, store, running lua
- `giorclient` — the `gior` binary: inline TUI (Bubble Tea) and the thin
  JSON-RPC server. Uses only the public `giorlib` API.
- `plugins/` — official Lua plugins.

Specs:
- all specs are in `specs` folder
- put new specs into `inbox`, when you start working on it into `started`, when you finished and verified everything into `done`
- if the spec in cancelled or user decided to not do it, put it into `cancelled` folder, so other agents can know which decisions we did not take
- if the spec is really old and has no value for next agents, put it in `archive`
