"""Summarize a TUI benchmark, including incomplete runs and usage coverage."""
import argparse
from collections import Counter, defaultdict
import json
from pathlib import Path
from statistics import mean, median, quantiles

from bench_run import rows
from bench_tasks import TASKS
from bench_tui import AGENTS


def stats(xs):
    xs = [x for x in xs if x is not None]
    return dict(n=len(xs), total=sum(xs), mean=mean(xs), median=median(xs),
                p95=quantiles(xs, n=20, method="inclusive")[18] if len(xs) >= 2 else xs[0],
                min=min(xs), max=max(xs)) if xs else None


def summarize(records, expected):
    requests = [m for r in records for m in r["requests"]]
    passes = [r for r in records if r["score"] == "pass"]
    priced = [r["cost_usd"] for r in records if r["cost_usd"] is not None]
    coverage = sum(r["requests_with_usage"] for r in records)
    known_cost = sum(priced) if priced else None
    complete_cost = len(priced) == len(records) and all(r["usage_complete"] for r in records)
    return dict(expected=expected, reported=len(records), passes=len(passes), score_out_of_100=100*len(passes)/expected,
                outcomes=dict(Counter(r["status"] for r in records)), requests_with_usage=coverage,
                request_count=sum(r["request_count"] for r in records),
                run_stats={k: stats([r[k] for r in records]) for k in (
                    "elapsed_s", "startup_s", "request_count", "input_tokens", "uncached_input_tokens", "output_tokens",
                    "cached_tokens", "cache_write_tokens", "reasoning_tokens", "cost_usd")},
                request_stats={k: stats([m.get(k) for m in requests]) for k in
                               ("elapsed_ms", "headers_ms", "first_bytes_ms", "first_text_ms", "request_bytes", "response_bytes")},
                cache_hit_pct=(100*sum(r["cached_tokens"] or 0 for r in records)/sum(r["input_tokens"] or 0 for r in records)
                               if any(r["input_tokens"] for r in records) else None),
                known_cost_usd=known_cost, cost_coverage_complete=complete_cost,
                cost_per_success_usd=known_cost/len(passes) if passes and known_cost is not None and complete_cost else None,
                successful_run_cost_usd=stats([r["cost_usd"] for r in passes]),
                successful_run_time_s=stats([r["elapsed_s"] for r in passes]))


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--prefix", default="trial")
    p.add_argument("--rates", type=Path, help="JSON: USD per million (input, output, cache_read, cache_write)")
    p.add_argument("--json", action="store_true")
    p.add_argument("--long", action="store_true", help="use the four-project long benchmark matrix")
    a = p.parse_args()
    rates = json.loads(a.rates.read_text()) if a.rates else None
    if rates and any(not isinstance(rates[k], (int,float)) or not 0 <= rates[k] < float("inf") for k in
                     ("input", "output", "cache_read", "cache_write")):
        p.error("rates must be nonnegative finite numbers")
    active, ended = defaultdict(dict), defaultdict(dict)
    for row in rows(a.root / "requests.jsonl"):
        if row["event"] == "start":
            active[row["run"]][row["request_id"]] = row
        else:
            ended[row["run"]][row["request_id"]] = row
    records = []
    for path in sorted((a.root / "runs").glob(f"{a.prefix}-*/result.json")):
        r = json.loads(path.read_text())
        reqs = list(ended[r["run"]].values())
        counts = Counter()
        measured = 0
        for m in reqs:
            u = m.get("usage")
            if not u:
                continue
            measured += 1
            i, o = u.get("input_tokens", 0), u.get("output_tokens", 0)
            details = u.get("input_tokens_details") or {}
            cache, cw = details.get("cached_tokens", 0), details.get("cache_write_tokens", 0)
            counts.update(dict(input_tokens=i, output_tokens=o, cached_tokens=cache, cache_write_tokens=cw,
                               uncached_input_tokens=max(0,i-cache), reasoning_tokens=(u.get("output_tokens_details") or {}).get("reasoning_tokens", 0)))
        r.update({k: counts[k] if measured else None for k in ("input_tokens", "output_tokens", "cached_tokens", "cache_write_tokens", "uncached_input_tokens", "reasoning_tokens")})
        r.update(request_count=len(active[r["run"]]), requests_with_usage=measured, usage_complete=measured == len(active[r["run"]]),
                 http_errors=sum(m.get("http_status", 599) >= 400 for m in reqs), requests=reqs)
        r["cost_usd"] = (sum(counts[k]*rates[v] for k,v in (("uncached_input_tokens", "input"), ("output_tokens", "output"),
                                                             ("cached_tokens", "cache_read"), ("cache_write_tokens", "cache_write")))/1e6
                         if rates and (measured or not r["request_count"]) else None)
        records.append(r)
    if a.long:
        from bench_long_tasks import PROJECTS
        selected = PROJECTS
    else:
        selected = TASKS
    groups = {a: summarize([r for r in records if r["agent"] == a], 5 * len(selected)) for a in AGENTS}
    total = summarize(records, 5 * len(selected) * len(AGENTS))
    by_task = {f"{a}/{t}": summarize([r for r in records if (r["agent"],r["task"]) == (a,t)], 5)
               for a in AGENTS for t in selected}
    if a.long:
        for group, selection in [(total, records), *((groups[a], [r for r in records if r["agent"] == a]) for a in AGENTS)]:
            group["input_coverage"] = dict(under_300k=sum((r["input_tokens"] or 0) < 300000 for r in selection),
                                           within_300k_500k=sum(300000 <= (r["input_tokens"] or 0) <= 500000 for r in selection),
                                           above_500k=sum((r["input_tokens"] or 0) > 500000 for r in selection))
    if a.json:
        print(json.dumps(dict(overall=total, agents=groups, by_task=by_task, runs=records, rates=rates), indent=2))
        return
    print("| Harness | Passed | Reported | /100 | Input avg | Output avg | Cache read avg | Cache write avg | Time avg s | p95 s | USD avg | USD per success | Usage observed |")
    print("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for name, g in (*groups.items(), ("Overall", total)):
        def fmt(x):
            return f"{x:.4f}" if x is not None else "—"
        def s(k, measure="mean"):
            return fmt((g["run_stats"][k] or {}).get(measure))
        print(f"| {name} | {g['passes']}/{g['expected']} | {g['reported']} | {g['score_out_of_100']:g} | "
              + " | ".join(s(k) for k in ("input_tokens", "output_tokens", "cached_tokens", "cache_write_tokens", "elapsed_s"))
              + f" | {s('elapsed_s','p95')} | {s('cost_usd')} | {fmt(g['cost_per_success_usd'])} | {g['requests_with_usage']}/{g['request_count']} |")


if __name__ == "__main__":
    main()
