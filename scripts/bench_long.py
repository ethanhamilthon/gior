"""Run ten sequential implementation tickets in each benchmark tmux session."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import random
import subprocess as sp
import sys
import time

from bench_long_tasks import GRADE, PROJECTS, fixture, tickets
from bench_run import rows
from bench_tui import AGENTS, capture, launch, prompt, tmux


def wait(root, agent, name, start, sent, limit):
    probe = root / "metrics" / (name + ".jsonl")
    retried = False
    recovered = set()
    while time.time() - sent < limit:
        time.sleep(2)
        all_rows = list(rows(probe))
        events = [x for x in all_rows[start:] if x["ts"] >= sent]
        opened = {e["request_id"] for e in events if e["event"] == "start"}
        closed = {e["request_id"] for e in events if e["event"] == "end"}
        primary = [e for e in events if e["event"] == "end" and (agent == "codex" or e["tools"])]
        if primary and not (opened-closed):
            e = primary[-1]
            if time.time() - (e["ts"] + e["elapsed_ms"]/1000) < 9:
                continue
            transient = (e.get("transport_error") or e.get("http_status", 599) in {429, 500, 502, 503, 504}
                         or (not e.get("usage") and e.get("response_status") in {None, "in_progress", "failed"}))
            if transient:
                if e["request_id"] not in recovered:
                    if len(recovered) >= 2:
                        return "api_error"
                    recovered.add(e["request_id"])
                    prompt(root, name, "The previous response was interrupted. Continue the same ticket from the files on disk; finish implementation and tests, then summarize.")
                continue
            if e.get("http_status", 599) >= 400:
                return "api_error"
            kinds = e.get("output_types") or []
            if e.get("response_status") in {"completed", "incomplete"} and "message" in kinds and not any("call" in x for x in kinds):
                return "finished"
        if not events and time.time() - sent > 14 and not retried:
            # Re-submit the buffered prompt, or retype if startup discarded it.
            retried = True
            pane = capture(root, name)
            if "Open the current ticket" in pane:
                tmux(root, "send-keys", "-t", f"={name}:", "Enter")
            else:
                prompt(root, name, "Open the current ticket in TICKET.md, implement it, run tests, and summarize the result.")
        if not events and time.time() - sent > 55:
            return "no_model_request"
    return "timeout"


def grade(run, expected):
    work = run / "work"
    profile = (run / "sandbox.sb").read_text() + "\n(deny network*)\n"
    tmp = run / "tmp"
    env = dict(PATH="/usr/bin:/bin", HOME=str(run / "home"), TMPDIR=str(tmp))
    try:
        out = sp.run(["/usr/bin/sandbox-exec", "-p", profile, sys.executable, "-I", "-c", GRADE],
                     input=expected,cwd=work,env=env,text=True,capture_output=True,timeout=45)
    except sp.TimeoutExpired:
        return "fail", "grade_timeout"
    (run / "grade.txt").write_text((out.stderr + "\n" + out.stdout)[-6000:])
    return ("pass", None) if out.returncode == 0 and out.stdout.strip() == "LONG_GRADE_OK" else ("fail","acceptance_tests")


def job(root, prefix, row, port, limit, expected):
    agent, task, rep = row
    name = f"{prefix}-{agent}-{task}-{rep}"
    run = root / "runs" / name
    boot = time.time()
    start = None
    log = []
    state = "startup_error"
    try:
        work = launch(root,agent,name,port,
            "Complete ten ordered implementation tickets in this Python 3.11 project. "
            "TICKET.md is replaced with the next ticket only after you finish the current one. "
            "Use the standard library only. Keep compatibility with earlier tickets; run relevant tests before each reply.\n")
        time.sleep(9)
        start = time.time()
        for number, ticket in enumerate(tickets(task), 1):
            (work / "TICKET.md").write_text(f"# Ticket {number}/10\n\n" + ticket + "\n")
            filename = root / "metrics" / (name + ".jsonl")
            offset = len(list(rows(filename)))
            sent = time.time()
            prompt(root, name, f"Open the current ticket in TICKET.md (ticket {number}/10), implement it, run tests, and summarize the result.")
            state = wait(root, agent, name, offset, sent, limit)
            usage = list(rows(filename))[offset:]
            log.append(dict(ticket=number, status=state, elapsed_s=round(time.time()-sent,3),
                            input_tokens=sum((e.get("usage") or {}).get("input_tokens",0) for e in usage)))
            (run / "stages.json").write_text(json.dumps(log,indent=2))
            if state in {"no_model_request", "timeout", "api_error"}:
                break
    except (sp.SubprocessError,OSError) as e:
        state = type(e).__name__
    elapsed = round(time.time()-start,3) if start else None
    try:
        (run / "pane.txt").write_text(capture(root,name))
        tmux(root,"send-keys","-t",f"={name}:","Escape")
        tmux(root,"kill-session","-t",name)
    except (sp.SubprocessError,OSError):
        pass
    if len(log)==10 and state=="finished":
        compliant,reason = grade(run,expected)
    else:
        compliant,reason = "fail","unfinished_tickets"
    record = dict(run=name,agent=agent,task=task,repeat=rep,score=compliant,reason=reason,status=state,
        elapsed_s=elapsed,startup_s=round(start-boot,3) if start else None,
        completed_tickets=sum(x["status"]=="finished" for x in log),stages=log)
    (run / "result.json").write_text(json.dumps(record))
    print(json.dumps(record),flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root",type=Path)
    p.add_argument("--port",type=int,default=18767)
    p.add_argument("--parallel",type=int,choices=range(1,11),default=10)
    p.add_argument("--ticket-timeout",type=int,default=420)
    p.add_argument("--pilot",action="store_true")
    a = p.parse_args()
    root = a.root.resolve()
    prefix = "pilot" if a.pilot else "long"
    matrix = ([(agent,"archive",1) for agent in AGENTS] if a.pilot else
              [(agent,task,rep) for agent in AGENTS for task in PROJECTS for rep in range(1,6)])
    random.Random(7815).shuffle(matrix)
    tests = {task:json.dumps(fixture(task)) for task in {r[1] for r in matrix}}
    matrix = [r for r in matrix if not (root / "runs" / f"{prefix}-{r[0]}-{r[1]}-{r[2]}").exists()]
    with ThreadPoolExecutor(max_workers=a.parallel) as pool:
        futures = [pool.submit(job,root,prefix,row,a.port,a.ticket_timeout,tests[row[1]]) for row in matrix]
        for fut in futures:
            fut.result()

if __name__=="__main__":
    main()
