# Native inline client

Replace Bubble Tea with x/term and a single inline prompt. Stream plain text into native scrollback. Keep commands, pickers, history, multiline paste and cancellation. No alternate screen, framework or changes to RPC or giorlib. Restore terminal state on exit.

Verify Go tests and exercise editing, streaming, resize and exit in a PTY.
The only mutable row is the prompt. Show the pending answer line or one picker match alongside the draft. Commit complete lines and flush the remainder on turn completion. Display embedded newlines as ↵. No Markdown styling or separate status footer.

Verified: make test, make lint, make build; macOS PTY smoke test with local streaming HTTP fixture, multiline paste, draft clearing, resize, /quit and termios restoration.
