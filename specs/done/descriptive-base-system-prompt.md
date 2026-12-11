# Descriptive base system prompt

Status: implemented.

## Goal

Make Gior's built-in system prompt a reference for the Python REPL and its built-in helpers, not a set of instructions for completing tasks. Keep the same tool and runtime behavior.

## Base prompt

Replace `SYSTEM_TEMPLATE` in `giorlib/src/giorlib/prompts.py` with:

```text
`python` executes code in a persistent Python REPL. Variables and imports persist between calls until the REPL resets. stdout and stderr are returned. The REPL displays the repr of the final expression when it has a displayable value, and displayable helper results can also appear from earlier top-level expressions.

Working directory: {cwd}

Built-in helpers available in the REPL:
{host}
```

Keep sourcing `{host}` from `giorlib.repl.host.SIGNATURES`. Each entry describes its signature and behavior, including relevant defaults and side effects. Do not duplicate the helper inventory in the prompt builder.

The base prompt does not prescribe when to use a helper or forbid alternatives such as `open()` or shell commands. It does not impose read-before-edit, batching, or response-format rules. Descriptions of actual runtime behavior, such as `sh()` not reading stdin or `edit()` checking match counts, remain.

## Scope

- Apply the new base prompt to all Gior clients through `giorlib`. No new profile, config option, or migration.
- Keep plugin prompt composition unchanged: enabled plugins may still append project rules or skill descriptions. Those sections are not part of the base prompt.
- Update `README.md` to say Gior has a short, descriptive base system prompt rather than no system prompt. Keep the single-tool claim.
- No changes to helper implementations, the tool schema, execution behavior, or the plugin API.

## Verification

- Add a focused test in `tests/test_prompts.py` for the rendered base prompt: an explicit cwd and the built-in helper reference are present, with no workflow or answer-format instructions.
- Retain coverage that plugin sections are appended after the base prompt; verify the assembled prompt at the backend boundary.
- Run the prompt tests and the workspace test suite. If benchmarking this change, compare the old and new prompt with the same model, effort, tasks, and plugin configuration; report success rate, cost per solved task, and elapsed time separately.
