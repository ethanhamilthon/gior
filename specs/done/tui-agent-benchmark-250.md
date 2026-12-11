# 250-run TUI benchmark

Replace Prime Agent with Codex and run a fresh matrix: ten software tasks, five repeats, five clients, and at most ten concurrent runs. Preserve the superseded pilot artifacts separately. Reuse the locked Gior build and pinned latest release clients, the same Responses provider, gpt-6-luna/low, isolated homes and TUI-only prompts. Keep the original four tasks and add six with deterministic hidden acceptance tests; report raw scores out of 50 per client and 250 overall, normalized scores, and usage/cost coverage.

The 250-run root is `/private/tmp/gbench250`; `live.md` is refreshed during execution, and `report.md` / `report.json` are generated after it and the no-request startup retry pass. The superseded run remains in `/private/tmp/gbench.gf05ir` and is not counted. Codex 0.175.0 uses a clean CODEX_HOME, the same provider via a dedicated Responses proxy, and the outer filesystem/network sandbox. Codex fast and ultrafast feature flags are off.

Task IDs: `parity`, `rect`, `rope`, `assign`, `mst`, `subseq`, `xor`, `schedule`, `pal`, `tree`. Currency estimates remain unavailable without provider prices per million input, output, cached read, and cache write tokens. Use `scripts/bench_report.py ROOT --rates PATH` when rates are known.

Completed: 250/250 scored, 140 passed. Scores: Gior 31/50, OMP 29/50, OpenCode 28/50, Pi 27/50, Codex 25/50. One scored attempt hit the wall-clock timeout and did not pass. Three no-request startup attempts were archived and retried; 1,401 of 1,403 requests reported usage.
