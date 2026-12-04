# The agent's globals: `t.define`, `t.host`

`t.define.name = value` sets a global in every agent VM, `t.define.fs.read = fn` replaces
one field, and nil removes it (`t.define.os.execute = nil`). An agent VM applies the
definitions before each tool call, so running sessions get changes too. Functions run in
the config VM; values are copied. `print` cannot be redefined.

`t.host` is a read-only table with the original helpers (`fs`, `sh`, `spawn`, `docs`), so a
definition can wrap them:

```lua
local t = require("tuse")
t.define.fs.write = function(path, text)
  assert(not path:match("%.lock$"), "do not write lock files")
  return t.host.fs.write(path, text)
end
t.define.hello = function(name) return "hi " .. name end
```
