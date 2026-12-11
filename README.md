# Gior — Unopinionated, Efficient AI Harness

Gior is a fully open-source AI harness with a single Python tool and a short, descriptive base system prompt.
Gior has a small core that can be extended with plugins and clients. It's designed to be fast and efficient, without imposing opinions on how you work with AI.

- **1 Tool: Python REPL.** Instead of calling multiple tools one by one, Gior combines them into a single Python call. This saves tokens and gets the job done faster.
- **Descriptive Base Prompt.** The built-in prompt describes the REPL and its helpers without prescribing a workflow or answer format. Enabled plugins can add project-specific instructions.
- **Any Provider, Any Plugins, Any Clients.** Think of Gior as a modular harness. Want a different provider? Switch in seconds. Don't like our TUI? Build your own GUI or an interface wherever you want. Or use official or community-driven plugins and clients.

<img src="docs/images/gior.png" width="900" alt="Gior terminal session on the left; 250-run TUI benchmark with success rates and estimated costs per solved task on the right">


## Installation

Gior requires Python 3.11 or later. Once `0.0.1` is on PyPI, install it in an
isolated tool environment:

```sh
uv tool install gior==0.0.1
# Or, inside a Python virtual environment:
python -m pip install gior==0.0.1

gior --help
gior                    # /connect to configure a provider interactively
gior rpc                # JSON-RPC over stdio; see docs/runtime.md
```

Install official plugins from the matching [GitHub Release](https://github.com/ethanhamilthon/gior/releases):

```sh
base=https://github.com/ethanhamilthon/gior/releases/download/v0.0.1
gior install \
  "$base/gior_local-0.0.1-py3-none-any.whl" \
  "$base/gior_skills-0.0.1-py3-none-any.whl" \
  "$base/gior_herdr-0.0.1-py3-none-any.whl"
```

The command enables discovered entry points
without overriding explicit `enabled = false` settings. See the [plugin guide](docs/plugins.md)
for configuration and manual enablement.

## Development

Install [uv](https://docs.astral.sh/uv/), then run `make dev` for the editable
workspace with its own `.gior` state and bundled plugins. `make install` installs
a standalone snapshot built from this checkout. `make test` runs the workspace
suite; `bash scripts/release-check.sh "$(mktemp -d)"` builds and smoke-tests all
five distribution pairs without uploading them. See the [release runbook](docs/release.md).

The benchmark image summarizes 250 TUI runs (success rate and estimated cost per
solved task); the [benchmark spec](specs/done/tui-agent-benchmark-250.md) describes
the run design.
