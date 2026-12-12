# Inline composer
Replace the prompt with one full-width charcoal field with padding and a bar cursor. Show model, usage placeholders and working directory underneath. Preserve streaming, picker and scrollback. Render hard breaks and soft wraps, navigate rows, keep cursor visible on small screens. Enter submits; Alt+Enter inserts a newline. Test editing, layout and redraw.

Verified: make test, make lint, make build and PTY smoke test for multiline paste, clear, exit and termios restoration.
