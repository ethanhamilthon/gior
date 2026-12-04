# Talking to the user: `t.pick`, `t.ask`, `t.info`, `t.error`, `t.render`

From the user config (commands, hooks), these ask the user through the client and block
until the answer comes (not available during config loading); they return nil if the user dismisses them.
- `t.pick(items, {title = ..., prefix = ...})`: the key of the chosen item. An item is a
  string or `{key = ..., label = ..., desc = ...}`.
- `t.ask(title, {prefix = ...})`: the text the user typed.

Notes are shown in the current session and kept in it, so a resumed session shows them again:
- `t.info(text)`, `t.error(text)`,
- `t.render(markdown, {prefix = ..., pin = ...})`: a render with a `pin` replaces the
  previous one with the same pin; an empty text with a pin removes it.

```lua
local t = require("tuse")
t.command.mode = function()
  local m = t.pick({"fast", {key = "deep", desc = "high effort"}}, {title = "Mode"})
  if m == "deep" then t.command.models{effort = "high"} end
  t.info("mode: " .. tostring(m))
end
```
