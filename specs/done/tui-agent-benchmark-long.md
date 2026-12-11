# Long-horizon TUI benchmark

Run four multi-module data-processing projects through ten ordered issue tickets in the same TUI conversation. Use five agents and five fresh repetitions (100 scored runs, at most ten in parallel); use the earlier pinned clients and models. Each project has multiple algorithmic kernels plus a versioned JSONL pipeline and integration acceptance tests. Measure cumulative reported input (including cached input) and target 300–500k per run without token padding. Always report actual totals and target coverage. Use separate warm-up runs to verify the staged protocol. Do not change tasks during scored runs.

The archive pilot completed all ten tickets on four harnesses (3.23–4.93 million total and 0.15–0.58 million uncached input tokens). Gior hit an upstream stream interruption during ticket 2. Scored runs permit up to two in-TUI continuation attempts on transient provider failure per ticket, within the original wall-clock limit. The scored matrix is complete. Local artifacts are in `/private/tmp/gbenchlong` (`live.md`, `report.md`, and `report.json`). Use Standard API list rates as an estimate; do not claim actual OAuth charges.

## Results

All 100 runs were scored; 3 passed: Pi 1/20, Codex 1/20, OMP 1/20, Gior 0/20, and OpenCode 0/20.

Reported cumulative input, including cached input, was 233,773,733 tokens in total (2,337,737 per run on average). **0/100** runs landed in the 300–500k target range; all 100 exceeded it. Usage was reported for 8,246 of 8,250 requests, so the totals reflect observed usage only.
