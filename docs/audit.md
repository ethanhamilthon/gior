# Release verification

`make lint package` runs vet and builds a release archive with static Lua and a SHA-256 checksum.

`make test` (alias: `make live`) runs a single `TestLiveE2E` with race detection and statement coverage. It makes multiple billable requests and requires model listing, image input, tool calls and token usage reporting. CI and ordinary `go test` runs exclude it.

The scenario exercises the public Go API, restart and resume, cancellation, session locks, steering, and two embedded Lua packages. It checks cross-package calls, skills, hooks, a Go module, nested completion, failed reload rollback and REPL state across reload. It only exercises the configured provider protocol.

The test reads the provider, model and effort from `~/.gior/main.db` in read-only mode, preferring the latest session in this checkout, then the latest session anywhere. It uses a fresh temporary `GIOR_HOME` and working directory without user plugins or prior history. Go removes the temporary database, including the provider key, on test cleanup.

SQLite ownership assumes a single machine with a local filesystem and a shared PID namespace. A reused PID may delay stale lock reclamation. Lua package code and client host functions are trusted; they can read files, execute programs and share state. A context cannot forcibly interrupt arbitrary native I/O. The 500 ms hook budget is not a guaranteed bound on the time needed to stop active tools. Consult the transport documentation for ACP scope.
