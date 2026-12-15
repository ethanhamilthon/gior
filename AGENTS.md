# AGENTS.md

Project rules:
- Everything in the project is English: UI, docs, specs, everything. Talk to the user in their language.
- Keep the core small. A new idea goes into a user plugin first; if that is impossible, into a client
  (TUI/RPC); only then propose a core change.
- Read-only by default, change code only after user gives a permission
- Commit after every done feature and bug fix

Packages:
- `giorlib` — core library: agent loop, providers/api, store, running lua
- `giorclient` — the `gior` binary: inline TUI and thin JSON-RPC server. Uses only the public `giorlib` API.
Tests:
- The whole project has exactly one test: the live E2E in `giorlib/e2e_test.go` (`make test`). Do not add other tests; extend this one when coverage is needed.
Live E2E:
- When running `make test` locally as an agent, read `~/.gior/main.db` in read-only mode outside the test. Use the latest session for the checkout root, falling back to the latest session anywhere. Look up only its provider; do not load history or plugins.
- Pass provider Name, Protocol, URL, Key and session Model, Effort as `GIORLIB_E2E_NAME`, `GIORLIB_E2E_PROTO`, `GIORLIB_E2E_BASE`, `GIORLIB_E2E_KEY`, `GIORLIB_E2E_MODEL`, `GIORLIB_E2E_EFFORT` in the child process environment only. Never print, save or commit credentials. Keep the test independent of local profile discovery and storage schemas. CI supplies its own settings.
