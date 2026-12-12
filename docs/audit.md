# Rewrite audit

Compared with the Rust runtime, RPC method table, prompts, helper definitions, TUI command list, official plugins and Makefile. This is a behavior checklist, not a compatibility guarantee.

| Area | Decision or verification |
|---|---|
| Lifecycle | Replace activations with one Start and ordered stream. Tests cover steering, rejected input, interrupted HTTP, Lua and shell, recovery after Stop, repeated Close, blocked consumer. |
| Storage | New schema, no migration. Snapshot reads use one transaction. Provider keys are stored literally. |
| Streaming | Replay tests cover chat, responses and messages with actual Lua and a second model request. Tests cover split SSE data, CRLF, JSON chat, malformed/truncated replies and stop reasons. Real accounts are opt-in. |
| REPL | Separate Lua states; native cancellation hook, process-group cancellation for sh. Helpers include docs and view. Error recovery preserves globals. Native crashes, os.exit and arbitrary blocking C calls are not recoverable in-process; no claim of worker-process isolation. |
| Plugins | local, skills and herdr retained; updated lifecycle names. Plugins are ordinary directories. No legacy remote-source installer or Rust plugin ABI. |
| Client | Native inline x/term prompt, searchable pickers, @ paths, text clipboard, history, plain text, tool previews. Not a verbatim Rust renderer: no exact diff counters, image clipboard pipeline or original key binding compatibility. |
| RPC | New method names map to Go; no activation IDs, no wire compatibility. |

## Local measurements

Apple M1 Pro, macOS arm64, Go 1.27.4, local release builds. `python3 scripts/compare.py path/to/giors` alternates 30 warm-cache runs per binary after two warmups, timing process spawn, JSON-RPC session list from a disposable home, and exit. Rust: 7.08 ms median, 10.89 MiB. Go: 17.12 ms, 16.76 MiB after stripping. This is a startup and size regression, not a measure of inference speed. No network in the benchmark.

`make bench`: warm VM `print(6*7)` including argument decoding and output capture ~2.39 µs per call (240 Go bytes, 12 allocations); start and close a saved empty session ~0.80 ms (22.5 KiB Go allocations). Go allocation counters exclude native Lua and SQLite allocations. Re-run after toolchain or dependency changes.

## Release checks

Run `make test lint package`, `python3 scripts/tty_test.py` and `make bench`. For paid probes create a private gitignored `live.local.json` containing `[{"Provider":{"Protocol":"responses","URL":"https://api.openai.com/v1","Key":"YOUR_LITERAL_KEY"},"Model":"your-model"}]`, then run `make live`. This checks answer and token accounting, without executing generated Lua. CI does not use those secrets. Linux runners test native builds; for static cross builds set LUA_SRC to an unpacked absolute Lua 5.4 source directory and use `sh scripts/linux.sh amd64` or `arm64` with Zig. Verify on native hosts before distributing. Tags matching `v*` trigger release after CI checks.
