# Release verification

- `make lint test`: vet and race tests. Includes SQLite process ownership, independent sessions, coroutine scheduling and hook ordering, shared shutdown grace period, reload rollback, REPL state, usage, model protocol fixtures, image validation, shell limits, plugin precedence and TUI interactions.
- `make package`: statically link Lua 5.4, build an archive and SHA-256 checksum. CI installs each architecture in a temporary prefix.
- `python3 scripts/protocol_test.py`: exercise package imports, tool execution, RPC, ACP new/prompt and cross-process resume against a local mock provider. Set `GIOR_BINARY` to test an installed build.
- `python3 scripts/tty_test.py`: pseudo-terminal, keyboard input, resize and clean exit.
- `make live` requires an explicit local `live.local.json` array of objects with `Provider` and `Model` fields. This calls external providers and can incur costs. Never commit credentials.

SQLite ownership assumes a single machine with a local filesystem and a shared PID namespace. A reused PID may delay stale lock reclamation. Lua package code and client host functions are trusted; they can read files, execute programs and share state. A context cannot forcibly interrupt arbitrary native I/O. The 500 ms hook budget is not a guaranteed bound on the time needed to stop active tools. Consult the transport documentation for ACP scope.
