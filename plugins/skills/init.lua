-- skills: list available skills (~/.agents/skills/*/SKILL.md) in the system prompt and file picker.
local gior = require("gior")
gior.docs("skills", "Discovers ~/.agents/skills/*/SKILL.md at startup. Match the description, then read(path) for instructions. Use @ mentions (skill:name) in the TUI or inspect the skill directory directly.")
local root = (os.getenv("HOME") or "") .. "/.agents/skills"

local function json_string(s)
  return '"' .. s:gsub('[%c"\\]', function(c)
    local map = { ['"'] = '\\"', ["\\"] = "\\\\", ["\n"] = "\\n", ["\r"] = "\\r", ["\t"] = "\\t" }
    return map[c] or string.format("\\u%04x", c:byte())
  end) .. '"'
end

local function unquote(v)
  v = v:gsub("^%s+", ""):gsub("%s+$", "")
  local q = v:sub(1, 1)
  if (q == '"' or q == "'") and v:sub(-1) == q and #v >= 2 then
    v = v:sub(2, -2)
    if q == '"' then v = v:gsub('\\"', '"') else v = v:gsub("''", "'") end
  end
  return v
end

-- Frontmatter: "---" first line, simple `key: value` pairs (folded `>`/`|` blocks supported).
local function metadata(path)
  local f = io.open(path, "r")
  if not f then return nil end
  local text = f:read(64 * 1024) or ""
  f:close()
  local lines = {}
  for line in (text .. "\n"):gmatch("(.-)\r?\n") do lines[#lines + 1] = line end
  if lines[1] ~= "---" then return nil end
  local meta, key, closed = {}, nil, false
  for i = 2, #lines do
    local line = lines[i]
    if line == "---" then closed = true; break end
    local k, v = line:match("^([%w_-]+):%s*(.*)$")
    if k then
      key = k
      if v == ">" or v == "|" or v == ">-" or v == "|-" then meta[k] = "" else meta[k] = unquote(v) end
    elseif key and line:match("^%s+%S") then
      local part = line:gsub("^%s+", "")
      meta[key] = meta[key] == "" and part or (meta[key] .. " " .. part)
    end
  end
  if not closed then return nil end
  return meta
end

local function discover()
  local skills = {}
  local list = io.popen('ls -1 "' .. root .. '" 2>/dev/null')
  if not list then return skills end
  local names = {}
  for name in list:lines() do names[#names + 1] = name end
  list:close()
  table.sort(names)
  for _, name in ipairs(names) do
    local path = root .. "/" .. name .. "/SKILL.md"
    local meta = metadata(path)
    if meta and type(meta.name) == "string" and meta.name:match("%S")
        and type(meta.description) == "string" and meta.description:match("%S") then
      skills[#skills + 1] = { name = meta.name, description = meta.description, path = path }
    end
  end
  return skills
end

local skills = discover()
if #skills > 0 then
  local lines = {}
  for _, s in ipairs(skills) do
    lines[#lines + 1] = string.format('{"name": %s, "description": %s, "path": %s}',
      json_string(s.name), json_string(s.description), json_string(s.path))
  end
  gior.system("# Available skills\nWhen a skill matches the user's task, use read(path) to load its SKILL.md instructions.\n"
    .. table.concat(lines, "\n"))
end

gior.mentions(function()
  local files = {}
  for _, s in ipairs(discover()) do files["skill:" .. s.name] = s.path end
  return files
end)
