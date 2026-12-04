return function(opts)
  local t = require("tuse")
  local paths = {}
  for _, dir in ipairs(opts.dirs or {".agents/skills", os.getenv("HOME") .. "/.agents/skills"}) do
    local r = t.host.sh([[for skill in "$SKILL_DIR"/*/SKILL.md; do
      [ ! -f "$skill" ] || printf '%s\0' "$skill"
    done]], {env = {SKILL_DIR = dir}})
    for path in r.out:gmatch("[^%z]+") do paths[#paths + 1] = path end
  end
  if #paths > 0 then
    t.system = t.system .. "\nAvailable skills (read the relevant SKILL.md before using it):\n" .. table.concat(paths, "\n")
  end
  t.command.skills = function()
    if #paths == 0 then return t.info("No skills found. Add <name>/SKILL.md to a configured skills directory and /reload.") end
    local path = t.pick(paths, {title = "Use a skill"})
    if path then return "Read and follow the skill in " .. path end
  end
end
