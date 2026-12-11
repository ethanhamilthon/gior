# File picker and file references

Status: implemented.

## Interaction

- Typing `@` at the start of a chat line or after whitespace opens the existing `app.pick()` / `Pick` prompt, titled `Choose a file`. Do not open it in slash commands, inside a word, or from pasted text. Reuse the existing `Pick`, filter, and rendering. Add directory navigation as a file-picker-specific behavior; leave other pickers unchanged.
- Preserve the draft and cursor while the picker is open. Tab on a directory opens that directory in the same picker and clears the filter; Tab on a file does nothing. A `../` navigation row appears at every level deeper than the starting directory: Tab or Enter on this row returns to the parent, and it is never inserted. Enter on a selected file or directory inserts an atomic reference at the trigger position and returns to the draft without submitting. Esc closes the picker and leaves a literal `@` at the trigger position with the cursor immediately after it.
- Show the current directory in the picker header. For built-in entries, use the basename as `Item.label` (with a trailing `/` for directories), the session-relative path as `Item.value`, and the parent directory as `Item.hint`. The inserted reference label is the basename without the visual `/` suffix. The existing filter matches the label or value, case-insensitively, with prefix matches first. Show the parent in the hint to distinguish duplicate basenames. Do not allow arbitrary custom entries in the picker.

## Shared picker design

Apply this design to the shared `Menu` renderer used by all `Pick` prompts and the `/` command menu. Leave text prompts (`Ask`) unchanged.

- Put a dark-gray separator at the top, above the title. Draw it with the box-drawing character `─` (U+2500), not hyphens, so it forms a continuous line. Keep the selection counter near its right edge, with one trailing line character: `─────────────────────── 10/16 ─`. The line and counter use the same dark gray.
- The counter is the one-based position of the highlighted row out of all rows in the current filtered list, not just the visible rows. Show it even when the full list fits; show `0/0` when there are no matches.
- Show at most six item rows at once. Up and Down move one item at a time and scroll the window as needed to keep the highlighted item visible.
- Render the title (and current directory, when present) in white, unbolded. Render inactive labels in gray and per-item descriptions in dark gray. Render the active label and its ASCII `>` marker in the accent color, without bold. Keep its description dark gray.
- Remove keyboard hints and standalone help notes. Keep per-item descriptions and error or empty states.

## Built-in candidates

| Entry | Policy |
| --- | --- |
| Files and directories | Start at the active session's working directory. List only immediate children of the current directory; filtering never searches descendants. |
| Hidden files and directories | Show them all, including `.git` whether it is a file or a directory. |
| Git-ignored files and directories | Show them. Do not invoke Git or read `.gitignore` or any other Git ignore rules. |

List the current directory on opening and after each navigation action, without blocking the TUI loop. Discovery reads directory entries only, not candidate file contents. If a directory cannot be opened, leave the user at the current level and show the error.

## Reference representation

- A reference has a display label and an absolute filesystem path. In the composer and the TUI's user-message history, render it as `@<label>` in the accent color. In the composer it is one editing unit: cursor movement skips over it, and Backspace/Delete remove it as a unit. Do not open the picker or create a reference from an ordinary typed `@AGENTS.md` string.
- Serialize to `@@@file{label}[absolute-path]` when submitting. For example, `@AGENTS.md` becomes `@@@file{AGENTS.md}[/workspace/gior/AGENTS.md]`. Escape `\`, `}`, and `]` with a backslash inside either field; encode newline, carriage return, and tab as `\n`, `\r`, and `\t`, respectively. Parse only well-formed references; malformed markers remain literal.
- Send and persist the serialized user message as ordinary text. Decode references when rendering saved user messages or restoring them into the composer from history. There is no storage or model API schema change. This is an editor token, not a guarantee about model tokenization.
- Neither selecting a file nor submitting its reference attaches, reads, or sends its contents. The agent can read the referenced file later with its usual tools if needed.

## Plugin API extension

Extend the optional v2 `Plugin` descriptor proposed in [System prompt plugins](system-prompt-plugins.md) with `filepick`. This is an additive capability under `gior.plugins.v2`, not an event kind. Existing v1 and v2 event-only factories keep working unchanged. A descriptor may provide `filepick` alongside `handlers` and `system_prompt`.

```python
from giorlib.plugins.api_v2 import Plugin


def create(config):
    def filepick() -> dict[str, str]:
        return {"Deployment notes": "/opt/team/docs/deploy.md"}

    return Plugin(filepick=filepick)
```

- `filepick` is a synchronous, zero-argument callable. A result maps **display label → absolute local file path**. Labels are used both in the picker and in the inserted reference. Relative paths and empty labels are invalid; directory entries are not supported. An empty dict contributes no entries.
- The TUI requests contributions from enabled plugins once per picker opening, off the UI loop, not on each keystroke. A non-TUI client does not invoke the hook by default. Skip failed or timed-out providers and invalid entries without hiding built-in results. Do not pass a session or change the process working directory for the hook.
- Merge contributions into the same `Pick` list. Use the label and path for filtering and show the parent directory in the hint. Deduplicate by absolute path: built-in entries win, then the first plugin in sorted plugin ID order. Distinct paths may have the same label.
- Plugin entries are explicit file shortcuts, not part of the directory listing. Show them at the starting level only, including entries outside the session directory; navigating does not invoke the hook again. Validate plugin paths as regular files without reading their contents. Selecting a plugin entry follows the same reference and submission rules as selecting a built-in entry.

## Verification

- Check that both `Pick` and the `/` command menu show at most six rows, scroll with the selection, and report the position relative to the full filtered list (including `0/0` for no matches).
- Exercise Enter, Esc, cursor movement, deletion, and editing around a reference in a multiline draft. Verify selection does not send a message and history/session restore renders the short form.
- Round-trip labels and paths with spaces, Unicode, and delimiter characters; verify malformed markers remain literal.
- Verify that the initial list and its filter only see immediate children. Verify Tab descends, the parent row returns up, and Enter inserts a single token for either a file or a directory. Cover hidden and ignored files and directories, including `.git`, and failed navigation.
- Check empty, invalid, failed, and overlapping plugin results as well as a valid file outside the session directory. Verify existing event-only plugins still work and candidate contents are never read by the picker.
- Update the public plugin documentation when implementing the hook.
