require('client').skill{
    name='gior',
    desc='Only for developing or debugging Gior itself, not for using Gior on other projects.',
    body=[=[
# Gior
Gior is a local coding agent. One executable runs a terminal UI (`gior`), a JSON-RPC server (`gior rpc`) or an Agent Client Protocol adapter (`gior acp`). Local means the process and tools run here; prompts, tool results and images can go to the selected model provider. Do not assume an offline model.

Source: https://github.com/ethanhamilthon/gior (Go module github.com/ethanhamilthon/gior). The working directory is the user's project, not necessarily this repository. Check `gior --version` and match the installed version before relying on main. The installer defaults to ~/.local/bin/gior. Read the skill named for the current mode for interaction details; read `plugins` before changing behavior.

## From startup to answer
1. giorclient/main.go selects the mode, profile and flags. The shared client (giorclient/client/client.go) resolves home and working directory, opens giorlib and loads built-ins, global packages, then eligible project packages. `--no-plugins` skips both user layers, not built-ins. `--exclude sh,write` suppresses selected built-in REPL registrations, not OS access.
2. The client selects a draft or resumes an ID in this directory. A draft becomes persistent on first prompt. Without an explicit provider the client prefers settings from the latest session here, then the latest anywhere, then a discovered/configured model. CLI options include --resume, --provider, --model and --effort; individual transports control session selection.
3. giorlib/agent.go manages turns, steering, session locks and events. One turn at a time per session; distinct sessions can work concurrently. At turn preparation giorlib/packages.go evaluates instructions including the sorted skill directory supplied by giorclient/client/skills.go. Only descriptions are advertised. In the agent Lua REPL, use print(skill("plugins")) to read a body. A skill is reference text, not a callable tool or an automatic hook.
4. giorlib/protocol.go maps conversation and the Lua tool to Chat Completions, Responses or Messages. The provider streams output; tool calls execute in a restricted Lua 5.4 environment. Print results explicitly. Globals persist per session in this runtime, not across process restarts. Reconstruct lost state from files or history. Trusted packages run separately and expose functions to this REPL.
5. Tool results feed later steps. Clients consume turn events differently: terminal rendering, RPC events or ACP updates. A rendered plugin notice is not an assistant message. State important results in the final answer.

## Storage and extension points
--home overrides GIOR_HOME, default ~/.gior. main.db holds sessions, images, provider settings including unencrypted credentials, shared data and locks. Never dump it for diagnostics. Back up the profile before migrations. Use a temporary home for tests; that alone does not disable project packages.

Prefer a scoped package to editing the executable. Project plugins live only under .gior/plugins in the working directory. AGENTS.md is not implicitly loaded; a package can inject it. For built-in changes see giorclient/client/init.lua (identity, cwd, tool descriptions), commands/ and skills/ (embedded at build time). UI behavior belongs in giorclient/tui, rpc or acp; the latter two share client/wire.go. The standalone Go library giorlib does not automatically install CLI packages. Its Runtime.Turn drives agent sessions; tool-free completions are separate.

In a source checkout see README.md, go.mod and Makefile. Use Go and CGO with a C compiler; Lua 5.4.9 is vendored in giorlib/internal/lua/src. `make package` builds a release archive; cross-build with GOOS, GOARCH and CC (zig cc on Linux, clang -arch on macOS). Run `go test ./...` and `make lint` locally; `make test` uses a live provider and may cost money. `make build` builds bin/gior; restart with the rebuilt binary for embedded changes. Reload is for user packages, not recompilation.
]=],
}
