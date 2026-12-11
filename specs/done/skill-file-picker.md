# Skills in the file picker

- The bundled `skills` plugin lists the same valid skills in the root `@` file picker as it does in the system prompt. Use the existing plugin hook to map each `skill:<name>` label to its absolute `SKILL.md` path.
- Selecting a skill inserts an ordinary atomic file reference: `@@@file{skill:<name>}[<absolute-path>]`, displayed as `@skill:<name>` in the draft.
- Esc in the file picker closes it and inserts a literal `@` at the trigger position, with the cursor immediately after it. The picker filter text is discarded. Ctrl+C cancellation remains unchanged.
- Verify plugin discovery, skill reference insertion, and Esc with a cursor in the middle of a draft.
