# TUI palette: lavender and grayscale

Use lavender (#C4B5FD, existing accent) as the only chromatic UI color. Keep the terminal default text color and neutral grays for contrast, including the composer, activity, reasoning and change counts. Distinguish additions and removals with signs, not green/red.

Darken the shared user message and input background from #303030 to #202020.

Markdown: replace cyan inline code and function names with accent. Keep accented keywords, headings and list markers. Replace green strings and yellow numbers with light gray. Keep muted comments, language labels, borders and separators. Preserve emphasis, wrapping and plain text.

Verify inline and fenced code (functions, strings, numbers, keywords and comments), streaming parity and status colors. Run go test ./giorclient.
