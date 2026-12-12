-- local: add project instructions (AGENTS.md in the working directory) to the system prompt.
local gior = require("gior")
gior.docs("local", "Reads AGENTS.md from the session working directory into the system prompt at startup.")
local RULES_FILE = "AGENTS.md"

local f = io.open(gior.session().cwd .. "/" .. RULES_FILE, "r")
if f then
  local rules = (f:read("a") or ""):gsub("^%s+", ""):gsub("%s+$", "")
  f:close()
  if rules ~= "" then
    gior.system(string.format([[
# Project rules (%s)
The following is the content of the %s file in the working directory: rules for this
project written by its maintainers. Follow them; they take precedence over defaults above.

<%s>
%s
</%s>]], RULES_FILE, RULES_FILE, RULES_FILE, rules, RULES_FILE))
  end
end
