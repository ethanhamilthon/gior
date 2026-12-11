# Compact activity labels

- Omit the article for single calls: `bash, edit, 2 writes`.
- Omit zero sides of line-change counts: `(+14)` or `(-5)`. If both
  sides are zero, omit the parentheses too.
- Show `writing...` while tool arguments stream and `running: <command>`
  for shell commands (or `running: <tool>` before a specific action is known).
- Append `thought <duration>` after the tool counts in the same row.
- Apply the same summary formatting to live and resumed steps.

Verified with the workspace test suite, including live and resumed activity rows.
