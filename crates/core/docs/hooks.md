# Hooks on session events: `t.on`

`t.on(event, fn)` calls `fn(data)` on each event. Hooks run one at a time on their own
thread, in order, so they never block the agent and may ask the user (`t.pick`, `t.ask`).
Errors are shown to the user.

Events and their data:
- `session_start {id, model, effort, provider, cwd, reason}`: reason is `startup`, `new` or `resume`,
- `session_end {id, reason}`: reason is `new`, `resume` or `exit`,
- `user_message {input}`,
- `agent_message {text, spawn_list}`: the agent's final answer (text with tool calls after it
  does not count); `spawn_list` are the ids of running background commands,
- `lua_start {code}`: the agent runs a `lua` tool call,
- `lua_end {code, output, ms, is_error}`: it is done; `output` is what the agent gets back.

```lua
local t = require("tuse")
t.on("agent_message", function(e)
  if #e.spawn_list > 0 then t.info(#e.spawn_list .. " commands still running") end
end)
t.on("lua_end", function(e)
  if e.ms > 10000 then t.info(("slow lua call: %d ms"):format(e.ms)) end
end)
```
