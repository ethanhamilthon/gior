"""Launch isolated benchmark agents through a dedicated tmux server."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shlex
import subprocess as sp
import time

AGENTS = ("gior", "pi", "opencode", "codex", "omp")
MODEL = "gpt-6-luna"


def put(path, obj):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(obj))


def tmux(root, *args, **kw):
    return sp.run(["tmux", "-S", str(root / "t.sock"), "-f", "/dev/null", *args], check=True, **kw)


def launch(root, agent, name, port, readme=None):
    run = root / "runs" / name
    run.mkdir(parents=True)
    home, work = run / "home", run / "work"
    tmp = run / "tmp"
    if agent == "prime":
        # macOS Unix socket addresses fit only 103 path bytes. Prime adds 53.
        tmp = root / "p" / hashlib.sha256(name.encode()).hexdigest()[:10]
        tmp.parent.mkdir(exist_ok=True)
    for path in (home, work, tmp):
        path.mkdir()
    if readme is not None:
        (work / "TASK.md").write_text(readme)
    token = (root / "token").read_text().strip()
    url = f"http://127.0.0.1:{port}/run/{name}/v1"
    user = Path.home()
    bins = root / "node/node_modules/.bin"
    node = (user / ".local/bin/node").resolve().parent
    py = (user / ".local/bin/python3").resolve().parent
    vpy = (root / "gior/bin/python").resolve().parent
    env = dict(HOME=str(home), TMPDIR=str(tmp) + "/", TERM="xterm-256color",
               PATH=":".join(map(str, (root / "bun/node_modules/.bin", bins, node, py, "/opt/homebrew/bin", "/usr/bin", "/bin"))),
               XDG_CONFIG_HOME=str(home / ".config"), XDG_DATA_HOME=str(home / ".data"),
               XDG_STATE_HOME=str(home / ".state"), XDG_CACHE_HOME=str(home / ".cache"),
               NO_COLOR="1", DO_NOT_TRACK="1", BENCH_TOKEN=token)
    model = dict(id=MODEL, name=MODEL, reasoning=True, input=["text"],
                 contextWindow=128000, maxTokens=32768, cost=dict(input=0, output=0, cacheRead=0, cacheWrite=0))
    catalog = dict(providers=dict(bench=dict(baseUrl=url, api="openai-responses", apiKey="BENCH_TOKEN", models=[model])))
    flags = ["--model", "bench/" + MODEL, "--thinking", "low", "--offline", "--no-skills", "--no-context-files"]
    if agent == "gior":
        put(home / ".gior/plugins.toml", {})  # empty TOML inline tables are not accepted at top level
        (home / ".gior/plugins.toml").write_text("")
        cli = [str(root / "gior/bin/gior")]
        seed = """import os
from giorlib.config import DB_PATH
from giorlib.store.db import Store
from giorlib.store.models import Provider
s=Store(DB_PATH)
s.save_provider(Provider('bench', %r, '$BENCH_TOKEN', 'responses'))
s.create_session('bench', %r, 'low', cwd=os.getcwd())
""" % (url, MODEL)
        sp.run([str(root / "gior/bin/python"), "-c", seed], cwd=work, env=env, check=True)
    elif agent == "pi":
        catalog["providers"]["bench"]["apiKey"] = token
        put(home / ".pi/agent/models.json", catalog)
        cli = [str(bins / "pi"), *flags, "--no-extensions", "--no-mcp", "--no-prompt-templates", "--no-themes"]
    elif agent == "prime":
        put(home / ".prime/agent/models.json", catalog)
        put(home / ".prime/agent/settings.json", {"agentTraces": {"enabled": False}, "onboardingShown": True})
        cli = [str(root / "prime/prime-agent"), *flags, "--no-prompt-templates", "--no-themes",
               "--daemon-socket", str(run / "p.sock")]
        env.update(PRIME_AGENT_CODING_AGENT_DIR=str(home / ".prime/agent"))
    elif agent == "codex":
        chome = home / ".codex"
        chome.mkdir()
        env.update(CODEX_HOME=str(chome), SHELL="/bin/bash")
        cfg = f'''model = "{MODEL}"
model_provider = "bench"
model_reasoning_effort = "low"
model_context_window = 128000
check_for_update_on_startup = false
web_search = "disabled"
approval_policy = "never"
sandbox_mode = "danger-full-access"
[model_providers.bench]
name = "Bench"
base_url = "{url}"
env_key = "BENCH_TOKEN"
wire_api = "responses"
[projects."{work}"]
trust_level = "trusted"
[analytics]
enabled = false
[features]
plugins = false
fast_mode = false
ultrafast_mode = false
'''
        (chome / "config.toml").write_text(cfg)
        # The outer macOS sandbox applies to Codex and all child processes.
        cli = [str(root / "codex/node_modules/.bin/codex"), "--no-daemon", "--no-alt-screen"]
    elif agent == "omp":
        # JSON is a valid YAML document.
        put(home / ".omp/agent/models.yml", catalog)
        (home / ".omp/agent/config.yml").write_text("setupVersion: 3\nupdate:\n  auto: false\n")
        cli = [str(bins / "omp"), *flags, "--no-extensions", "--no-rules", "--no-title", "--no-lsp", "--no-tools",
               "--tools", "read,bash,edit,write,grep,glob"]
    else:
        cfg = dict(autoupdate=False, share="disabled", instructions=[], mcp={}, plugin=[],
                   model="bench/" + MODEL, small_model="bench/" + MODEL,
                   provider={"bench": {"npm": "@ai-sdk/openai", "name": "Bench",
                                       "options": {"baseURL": url, "apiKey": "{env:BENCH_TOKEN}"},
                                       "models": {MODEL: {"name": MODEL, "reasoning": True,
                                                          "options": {"reasoningEffort": "low"},
                                                          "limit": {"context": 128000, "output": 32768}}}}})
        put(home / ".config/opencode/opencode.json", cfg)
        env.update(OPENCODE_DISABLE_MODELS_FETCH="1", OPENCODE_DISABLE_AUTOUPDATE="1", OPENCODE_DISABLE_LSP_DOWNLOAD="1")
        cli = [str(bins / "opencode"), "--pure", "--auto", "-m", "bench/" + MODEL]
    # Fix the process environment at the exec boundary, not at tmux's server.
    def q(path):
        return json.dumps(str(path))
    profile = f'''(version 1)
(allow default)
(deny file-read* (subpath {q(user)}) (subpath {q(root)}) (subpath "/private/tmp/gbench250") (subpath "/private/tmp/gbench.gf05ir"))
(allow file-read* (subpath {q(run)}) (subpath {q(tmp)}) (subpath {q(root / 'node')})
 (subpath {q((root / 'codex').resolve())}) (subpath {q((root / 'prime').resolve())})
 (subpath {q((root / 'bun').resolve())}) (subpath {q((root / 'gior').resolve())}) (subpath {q((root / 'node').resolve())})
 (subpath {q(node.parent)}) (subpath {q(py.parent)}) (subpath {q(vpy.parent)}))
(allow file-read-metadata)
(deny file-write*)
(allow file-write* (subpath {q(run)}) (subpath {q(tmp)}) (literal "/dev/null") (regex #"^/dev/ttys[0-9]+$"))
(deny network-outbound)
(allow network-outbound (remote tcp "localhost:{port}") (remote unix-socket))
'''
    profile_file = run / "sandbox.sb"
    profile_file.write_text(profile)
    args = ["/usr/bin/sandbox-exec", "-f", str(profile_file), "/usr/bin/env", "-i",
            *[f"{key}={value}" for key, value in env.items()], *cli]
    script = run / "launch.sh"
    script.write_text("#!/bin/sh\nexec " + shlex.join(args) + "\n")
    script.chmod(0o700)
    tmux(root, "new-session", "-d", "-s", name, "-x", "125", "-y", "38", "-c", str(work), str(script))
    return work


def prompt(root, name, text):
    tmux(root, "send-keys", "-t", f"={name}:", "-l", "--", text)
    tmux(root, "send-keys", "-t", f"={name}:", "Enter")


def capture(root, name):
    return tmux(root, "capture-pane", "-pt", f"={name}:", "-S", "-1000", capture_output=True, text=True).stdout


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--port", type=int, default=18765)
    p.add_argument("--agents", nargs="+", choices=AGENTS, default=AGENTS)
    p.add_argument("--prefix", default="smoke")
    a = p.parse_args()
    for agent in a.agents:
        launch(a.root, agent, f"{a.prefix}-{agent}", a.port)
    time.sleep(5)
    for agent in a.agents:
        name = f"{a.prefix}-{agent}"
        try:
            if agent == "prime" and "Not now" in capture(a.root, name):
                tmux(a.root, "send-keys", "-t", f"={name}:", "Down", "Enter")
                time.sleep(1)
            prompt(a.root, name, "Reply with exactly BENCH_OK and do not call any tools.")
        except sp.CalledProcessError:
            print(f"TUI startup failed: {name}", flush=True)


if __name__ == "__main__":
    main()
