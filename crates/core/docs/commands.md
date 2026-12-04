# Slash commands, models and completes: `t.command`, `t.models`, `t.complete`

Built-in commands: `/new`, `/resume`, `/models`, `/reload`, `/providers`. `/quit` and `/context`
are reserved for clients. Clients run commands from a picker (`/` at the start of a word in
the TUI): typed text after a command name is never parsed, a command opens a picker or asks.

Any command reads as a function that runs it as if picked. Its argument can be any Lua value:
- `t.command.models()` opens the model picker; `t.command.models{provider = ..., model = ...,
  effort = ...}` switches the model of the session and the default for new ones. A missing
  field keeps its value; `effort` is one of `low`, `medium`, `high`, `xhigh`, `max`. A switch
  during a turn applies once it is over. Called in init.lua, it applies at startup.
- `t.command.providers()` opens the providers menu (list, add, update, remove);
  `t.command.providers{name = ..., base_url = ..., api_key = ..., protocol = ...}` adds a
  provider or updates it (a missing field keeps its value), `{name = ..., remove = true}`
  removes it. `t.provider` does the same (`docs("config")`).
- `t.models()` returns the models of every provider as `{provider = ..., id = ...}` tables;
  it waits for the providers to answer.

Custom commands: a function, or a table with a description and an argument name. The
argument defaults to the name of the function's first parameter; the client asks for it
(a string). From Lua the argument is whatever is passed, nil if nothing. If the function
returns a string, it is sent to the agent as a prompt.

```lua
local t = require("tuse")
t.command.review = function(path) return "Review " .. path end
t.command.todo = {run = function() return "Show TODO.md" end, desc = "Read the TODO"}
t.command.review = nil  -- remove it
t.command.new()         -- start a new session, as if picked
t.command.models{model = "gpt-5", effort = "high"}
for _, m in ipairs(t.models()) do print(m.provider, m.id) end
```

Completes are named text snippets the user inserts into prompts (`#name` in the TUI);
names use letters, digits, `_` and `-`:

```lua
t.complete.rules = "Keep functions short."
```
