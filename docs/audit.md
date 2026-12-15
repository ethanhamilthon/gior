# Release verification

`make lint package` runs vet and builds a release archive with static Lua and a SHA-256 checksum.

`make test` (alias: `make live`) runs core tests including `TestLiveE2E` with race detection and statement coverage. It makes multiple billable requests and requires model listing, image input, tool calls and token usage reporting. Ordinary `go test` runs exclude it.

The scenario exercises the runtime and its internal persistence helpers, restart and resume, cancellation, session locks, steering, and two embedded Lua packages. It checks cross-package calls, skills, hooks, a Go module, nested completion, failed package registration rollback and REPL state across reload. It only exercises the configured provider protocol.

The test accepts only environment variables. Set these in the shell before `make test`, or in GitHub **Settings → Secrets and variables → Actions**:

| Variable | GitHub setting | Value |
| --- | --- | --- |
| `GIORLIB_E2E_NAME` | Variable | Provider name, e.g. `e2e` |
| `GIORLIB_E2E_PROTO` | Variable | `chat`, `responses` or `messages` |
| `GIORLIB_E2E_BASE` | Variable | Provider API base URL accessible from the runner |
| `GIORLIB_E2E_MODEL` | Variable | Model ID |
| `GIORLIB_E2E_EFFORT` | Variable | Optional reasoning effort |
| `GIORLIB_E2E_KEY` | Secret | API key |

CI runs the live job once per push or manual run on `main`, never for pull requests. Releases require both build and live jobs to pass. Missing required settings fail the live job.

The test uses a fresh temporary `GIOR_HOME` and working directory without user plugins or prior history. Go removes the temporary database, including the provider key, on test cleanup.

SQLite ownership assumes a single machine with a local filesystem and a shared PID namespace. A reused PID may delay stale lock reclamation. Lua package code and client host functions are trusted; they can read files, execute programs and share state. A context cannot forcibly interrupt arbitrary native I/O. The 500 ms hook budget is not a guaranteed bound on the time needed to stop active tools. Consult the transport documentation for ACP scope.
