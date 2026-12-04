# The current session (read-only): `t.session`

`t.session()` returns a table of the current session; `t.session.key` reads one field:
`id`, `cwd`, `provider`, `model`, `effort`, `title`, `busy`, `resumed`, `usage`, `context`,
`messages`, `spawns`, `system`, `created_at`, `updated_at` (nil until saved).

It is read-only: assigning a field is an error. Switch the model with
`t.command.models{provider = ..., model = ..., effort = ...}` (`docs("commands")`).

```lua
local t = require("tuse")
print(t.session().cwd, t.session.model)
t.command.models{effort = "high"}
```
