# Five-agent TUI benchmark

Run the current Gior checkout and pinned latest Pi, OpenCode, Prime Agent and OMP, using four identical software tasks and five fresh repeats per agent/task (100 runs). Submit prompts through tmux TUI panes only. Use clean per-run homes/worktrees, no optional plugins or inherited context, and at most ten concurrent runs. Keep credentials in a loopback-only Responses reverse proxy using the single configured Gior provider. Enforce `gpt-6-luna` and `low`; do not substitute another model. Keep scoring tests out of agent worktrees. Count a pass only when the task's acceptance tests pass; calibrate difficulty without guaranteeing a score or changing tests after scored runs. Run a TUI smoke test for each client first.

## Trial protocol

- Current checkout build: `giortui` / `giorlib` 0.1.0 (locked, non-editable); Pi 1.9.0, OpenCode 1.19.6, Prime Agent 0.10.8 (release archive checksum verified), OMP 19.4.11, Bun 1.4.5.
- Tasks: offline dynamic parity constraints, rectangle-union area/perimeter, mutable affine sequence, canonical minimum-cost assignment. Same prompts, test cases, and 420s wall-clock limit for all harnesses; one pilot per task on Gior is separate from the 100. The difficulty target is a calibration goal, not a score cap.
- Score is all hidden cases passed, even if the TUI timed out after producing a correct file. Each harness has 20 trials; `/100` is its success percentage, and the overall raw denominator is 100 trials. Preserve no-request startup failures as archived artifacts if retried after an infrastructure fix.
- Each invocation has a distinct work directory and fresh HOME, no inherited environment or optional resources. macOS sandbox restricts writes and outbound TCP. Native harness tools and default prompts are not equalized. Tool execution may differ by harness. No agent prompt is sent by RPC, SDK, or headless CLI.
- The benchmark uses the provider configured in Gior, via a streaming loopback reverse proxy. Streaming and non-streaming usage are recorded when reported by the upstream. Auxiliary requests through the proxy count toward usage and cost, including OpenCode title generation. Cache hits are measured, not reset or assumed absent.
- Start latency is launch to prompt submission; run time is prompt submission to final main response (or stop), excluding grading and the final quiescence check. Report both means and distributions. Counting `/100` while incomplete uses the planned denominator; use the reported count for progress.
- USD fields require actual provider rates per million input, output, cache-read and cache-write tokens. Estimate = `(input - cache_read)*input_rate + output*output_rate + cache_read*read_rate + cache_write*write_rate`, divided by one million. Rates must match the provider billing convention. Cost per success includes the cost of failed attempts; show separately the mean cost of successful runs alone. Do not report missing cost as zero.

## Artifacts

The local trial root is `/private/tmp/gbench.gf05ir` (keep private; contains a local proxy token). `requests.jsonl` contains API request/response metadata and detailed provider usage, not prompt or response text. `runs/*/` contains per-run config, final tmux capture, workspace and test verdict. Startup retries are archived outside `runs/`. `report.md` and `report.json` are generated after the trial and retry pass complete.

```sh
python3 scripts/bench_report.py /private/tmp/gbench.gf05ir
python3 scripts/bench_report.py /private/tmp/gbench.gf05ir --rates /path/to/rates.json --json
```
