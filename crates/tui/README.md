# TUI configuration

The terminal client reads these optional settings from `t.client` in `tuse.lua`:

```lua
local t = require("tuse")

t.client.lines.picker = 8
t.client.ui.input.complete = "#88aaff"
t.client.ui.picker.arrow = "#88aaff"
t.client.code.muted = "#808080"
t.client.markdown.muted = "#808080"
t.client.bg.agent = "#20242b"
t.client.spaces.agent = { top = 1, bottom = 1, margin_bottom = 1 }
```

`lines.picker` caps the total picker height, including the title, query and spacing.
It defaults to 12; use `-1` to let the picker grow to the available terminal height.

`bg` sets full-width backgrounds. `spaces` accepts `top` and `bottom` for padding
inside the background, and `margin_top` and `margin_bottom` for blank rows outside it.
All four default to zero. The prefix stays on its content row, below the top spacing.
Both settings take the same element names: `user`, `agent`, `render`, `thinking`,
`code`, `output`, `info`, `input`, `picker`.

Foreground colors (formerly under `theme`) and backgrounds use `#rrggbb` strings.
Foreground groups and tokens:

- `ui`: `thinking`, `info` (notice text), `error`, `output`, and `lines` (e.g. `… +3 lines`).
  `user` colors sent messages and their prefix, without changing the input.
  `faint` (context and background tasks), `rule` (notice borders), and `accent`
  (tool name and marker) remain available.
- `ui.input`: `title`, `text`, `complete` (known `#name` tokens).
- `ui.picker`: `title`, `text` (query), `element` (item label), `arrow` (selection
  marker), `description` (item details and no-matches hint). An explicit
  `prefix.selected.color` overrides `ui.picker.arrow`.
- `code`: `comment`, `string`, `constant`, `keyword`, `function`, `muted` (Lua
  punctuation and operators, plus punctuation in fenced code).
- `markdown`: `heading`, `link`, `code` (inline and fenced code text), `border`,
  `muted` (markers such as heading hashes, bullets, and ordered-list numbers).
## File picker

Type `@` to search project files, including dotfiles and git-ignored files.
Type a directory prefix (`~/dotfiles/`, `/tmp/`, `../` or `src/`) to browse that
location instead. Enter opens a selected directory or inserts the selected file
with the path prefix you typed.
