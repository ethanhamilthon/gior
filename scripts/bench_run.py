"""Run the 100-run TUI matrix and score submissions outside the TUI."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import random
import subprocess as sp
import sys
import shutil
import time

import bench_tasks as tasks
from bench_tui import AGENTS, capture, launch, prompt, tmux


def rows(path):
    if path.exists():
        for line in path.read_text().splitlines():
            try:
                yield json.loads(line)
            except json.JSONDecodeError:
                pass


def grade(run, tests):
    work = run / "work"
    if not (work / "solution.py").is_file() or (work / "solution.py").is_symlink():
        return dict(score="fail", reason="missing solution.py", passed_cases=0)
    # Run isolated from the upstream, original home, other jobs, and local proxy.
    profile = (run / "sandbox.sb").read_text() + "\n(deny network*)\n"
    env = dict(PATH="/usr/bin:/bin", HOME=str(run / "home"), TMPDIR=str(work))
    for i, (data, expected) in enumerate(tests):
        try:
            out = sp.run(["/usr/bin/sandbox-exec", "-p", profile, sys.executable, "-I", "solution.py"],
                         cwd=work, env=env, input=json.dumps(data), capture_output=True, text=True,
                         timeout=7 if i >= len(tests)-2 else 2)
            if out.returncode:
                reason = f"exit {out.returncode}"
            elif json.loads(out.stdout) != expected:
                reason = "wrong answer"
            else:
                continue
        except (ValueError, UnicodeError):
            reason = "invalid JSON output"
        except sp.TimeoutExpired:
            reason = "test timeout"
        return dict(score="fail", reason=reason, passed_cases=i)
    return dict(score="pass", reason=None, passed_cases=len(tests))


def run_job(root, prefix, row, port, timeout, tests):
    agent, task, rep = row
    name = f"{prefix}-{agent}-{task}-{rep}"
    run = root / "runs" / name
    boot = time.time()
    started = None
    finished = None
    outcome = "startup_error"
    try:
        launch(root, agent, name, port, tasks.COMMON + "\n\n" + tasks.TASKS[task] + "\n")
        time.sleep(5)
        if agent == "prime" and "Not now" in capture(root, name):
            tmux(root, "send-keys", "-t", f"={name}:", "Down", "Enter")
            time.sleep(1)
        if agent == "codex":
            for _ in range(12):
                if "GPT-6-Luna low" in capture(root, name):
                    break
                time.sleep(1)
        started = time.time()
        prompt(root, name, "Read TASK.md and implement the specified solution. Save solution.py, then finish with a short summary.")
        tried_enter = False
        while time.time() < started + timeout:
            time.sleep(2)
            metrics = root / "metrics"
            history = (list(rows(metrics / (name + ".jsonl"))) if metrics.is_dir()
                       else [r for r in rows(root / "requests.jsonl") if r["run"] == name])
            pending = {r["request_id"] for r in history if r["event"] == "start"} - {r["request_id"] for r in history if r["event"] == "end"}
            # Exclude auxiliary no-tool requests (e.g. OpenCode session titles).
            main = [r for r in history if r["event"] == "end" and (r["tools"] or agent == "codex")]
            if main and not pending:
                last = main[-1]
                end = last["ts"] + last["elapsed_ms"]/1000
                if time.time() - end >= 12:
                    if last.get("response_status") == "completed" and "message" in last.get("output_types", []) and not any("call" in x for x in last["output_types"]):
                        outcome, finished = "finished", end
                        break
                    if last.get("http_status", 599) >= 400 or last.get("transport_error"):
                        outcome, finished = "api_error", end
                        break
            if agent == "codex" and not history and not tried_enter and time.time() - started > 8:
                tried_enter = True
                tmux(root, "send-keys", "-t", f"={name}:", "Enter")
            if not history and time.time() - started > 40:
                outcome = "no_model_request"
                break
        else:
            outcome = "timeout"
    except (OSError, sp.SubprocessError) as exc:
        outcome = type(exc).__name__
    finally:
        measured = finished or time.time()
        try:
            (run / "pane.txt").write_text(capture(root, name))
            tmux(root, "send-keys", "-t", f"={name}:", "Escape")
            tmux(root, "kill-session", "-t", name)
        except (OSError, sp.SubprocessError):
            pass
    try:
        verdict = grade(run, tests)
    except (OSError, sp.SubprocessError) as exc:
        verdict = dict(score="ungraded", reason=type(exc).__name__, passed_cases=0)
    record = dict(run=name, agent=agent, task=task, repeat=rep, status=outcome,
                  elapsed_s=round(measured-started, 3) if started else None,
                  startup_s=round(started-boot, 3) if started else None, total_cases=len(tests), **verdict)
    (run / "result.json").write_text(json.dumps(record) + "\n")
    print(json.dumps(record), flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--port", type=int, default=18765)
    p.add_argument("--parallel", type=int, choices=range(1,11), default=10)
    p.add_argument("--timeout", type=int, default=420)
    p.add_argument("--prefix", default="trial")
    p.add_argument("--pilot", action="store_true", help="one repeat per task, one agent only")
    p.add_argument("--pilot-agent", choices=AGENTS, default="gior")
    p.add_argument("--pilot-task", choices=tuple(tasks.TASKS))
    p.add_argument("--retry-startup", action="store_true", help="archive and retry only runs that never made a model request")
    a = p.parse_args()
    matrix = [(agent, task, rep) for rep in range(1, (1 if a.pilot else 5) + 1)
              for task in ((a.pilot_task,) if a.pilot and a.pilot_task else tasks.TASKS)
              for agent in ((a.pilot_agent,) if a.pilot else AGENTS)]
    random.Random(27435).shuffle(matrix)
    a.root = a.root.resolve()
    tests = {task: tasks.cases(task) for task in tasks.TASKS}
    if a.retry_startup:
        requested = {m["run"] for m in rows(a.root / "requests.jsonl")}
        for agent, task, rep in matrix:
            name = f"{a.prefix}-{agent}-{task}-{rep}"
            run = a.root / "runs" / name
            verdict = run / "result.json"
            if verdict.exists() and name not in requested and json.loads(verdict.read_text())["status"] != "finished":
                archive = a.root / "startup-attempts" / str(time.time_ns()) / name
                archive.parent.mkdir(parents=True)
                shutil.move(run, archive)
    matrix = [r for r in matrix if not (a.root / "runs" / f"{a.prefix}-{r[0]}-{r[1]}-{r[2]}").exists()]
    with ThreadPoolExecutor(max_workers=a.parallel) as pool:
        futures = [pool.submit(run_job, a.root, a.prefix, row, a.port, a.timeout, tests[row[1]]) for row in matrix]
        for future in futures:
            future.result()


if __name__ == "__main__":
    main()
