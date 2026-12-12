# TUI composer and activity footer

Scope: giorclient TUI only. Keep Lua execution, RPC events and stored history unchanged.

- Omit Lua tool code and results from the transcript. Preserve assistant text and turn errors.
- Remove the working/reasoning preview above the input. Preserve streaming assistant text.
- Footer: model/effort on the left, centered activity, usage on the right (↑1144 ↓14 C— CTX1158). Remove CWD. Avoid overlap on narrow terminals.
- During a turn animate a star and show elapsed whole seconds as `n sec` in bold lavender (#C4B5FD). Use a local accent constant. Reset on start, stop ticking and clear the center on finish, cancellation or failure.
- Show a filtered list below the input for @ files and / commands. Mark the active entry with a lavender >. Keep selection visible during navigation. Separate the open list from the footer with a horizontal rule. Retain the footer while picking.
- Track the transcript edge dynamically. Growing the input or picker may scroll the transcript; shrinking must keep the input adjacent to the transcript and leave surplus rows below the footer. Clear obsolete rows and preserve cursor position.

Verification: exercise repeated multiline grow/shrink, picker navigation and dismissal, terminal resize and streaming during edits. Test idle/busy footer alignment, timer reset, hidden tool events and narrow layouts. Run go test ./giorclient.
