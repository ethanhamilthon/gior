# Stream reasoning in the TUI activity line

Scope: giorclient TUI only. Use public giorlib events; no changes to core, RPC, persistence or plugins. Supersede the earlier no-preview decision only within the existing activity line. Assistant text remains permanent Markdown, including the tool-start flush in ../done/tui-tool-flush.md. Reasoning is temporary plain text: never send it to Markdown, scrollback or /copy.

## Appearance

    ✳ 0 sec · thinking...
    ✶ 2 sec · reasoning: I need to check the renderer
    ✻ 4 sec · reasoning: …how the renderer handles streaming
    ✽ 5 sec · writing...
    ✻ 6 sec · read giorclient/render.go
    ✳ 14 sec +12 -4 · reasoning: Now I should verify the tests
    ✓ 18 sec +12 -4

Reuse the animated accent star, bold turn timer and muted monochrome change counts with explicit + and - signs. Use muted `· reasoning:` and softer gray italic text. No extra rows, borders or spinners. Keep steering priority and existing behavior when no reasoning is available.

## Events

- turn.started: clear the preview and start with thinking...
- reasoning.delta: append provider-supplied text to the current preview. The first nonempty delta of a new reasoning phase replaces the previous activity and starts fresh.
- text.delta: on nonempty text, clear the preview, show writing... and stream Markdown as usual.
- tool.started: clear the preview, flush pending commentary and use existing wrapped tool activity. Never print raw tool arguments. Keep the latest activity after tool.finished until replaced.
- step.started / step.finished: never concatenate reasoning across steps. Do not erase the last tool status merely because a new step starts. A step covers one generation and all its tool calls. Failure may skip step.finished.
- Error, cancellation or turn.finished: discard preview; preserve existing error and completion output.

## Rendering and verification

Sanitize terminal controls and collapse whitespace including line breaks across chunks. Append until full, then show a leading ellipsis and the newest fitting suffix. Measure terminal cells, preserve Unicode characters, account for prefix width and resize, and truncate safely even when the prefix alone cannot fit. Never wrap. Use a bounded tail and existing frame cadence, not a redraw per token.

Test phase transitions across multiple tools and steps, steering, no-reasoning fallback, errors, cancellation, next turn, narrow layouts, Unicode, resizing and split whitespace. Check that preview text never enters the transcript or clipboard. Run go test ./giorclient and inspect streaming in a terminal.
