# AGENTS.md

Project rules:
- Everything in the project is English: UI, docs, specs, everything. Talk to the user in their language.
- Keep the core small. A new idea goes into a plugin first; if that is impossible, into a client
  (TUI/RPC); only then propose a core change.
- Read-only by default, change code only after user gives a permission
- Commit after every done feature and bug fix

Packages:
- `giorlib` — core library: agent loop, providers/api, store, running lua
- `giorclient` — the `gior` binary: inline TUI and thin JSON-RPC server. Uses only the public `giorlib` API.
- `plugins/` — official Lua plugins.
