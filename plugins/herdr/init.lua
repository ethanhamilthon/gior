-- herdr: report Gior lifecycle events to Herdr's pane reporting CLI (only inside a Herdr pane).
local gior = require("gior")
gior.docs("herdr", "Reports lifecycle to the Herdr CLI when running in a Herdr pane.")
local pane = os.getenv("HERDR_PANE_ID")
if not pane or pane == "" then return end

local executable = os.getenv("HERDR_BIN") or "herdr"
local probe = io.popen("command -v " .. executable .. " 2>/dev/null")
local found = probe and probe:read("l")
if probe then probe:close() end
if not found or found == "" then return end
executable = found

local function q(s) return "'" .. tostring(s):gsub("'", "'\\''") .. "'" end

local counter = 0
local function seq()
  counter = counter + 1
  return string.format("%d%06d", os.time(), counter % 1000000)
end

local function send(...)
  local parts = { q(executable) }
  for _, a in ipairs({ ... }) do parts[#parts + 1] = q(a) end
  local ok = os.execute(table.concat(parts, " "))
  if not ok then gior.log("herdr: command failed: " .. table.concat(parts, " ")) end
end

local function common()
  return "--source", "gior", "--agent", "gior", "--seq", seq()
end

-- Display metadata is separate from lifecycle reporting, so renaming
-- never changes the agent's working/idle state.
local function report_title(title)
  local s1, s2, s3, s4, s5, s6 = common()
  if type(title) == "string" and title ~= "" then
    send("pane", "report-metadata", pane, s1, s2, s3, s4, s5, s6, "--applies-to-source", "gior",
      "--title", title, "--token", "title=" .. title)
  else
    send("pane", "report-metadata", pane, s1, s2, s3, s4, s5, s6, "--applies-to-source", "gior",
      "--clear-title", "--clear-token", "title")
  end
end

local function release()
  local s1, s2, s3, s4, s5, s6 = common()
  send("pane", "release-agent", pane, s1, s2, s3, s4, s5, s6)
end

local function refresh()
  local session = gior.session()
  if not session then release(); return end
  local s1, s2, s3, s4, s5, s6 = common()
  send("pane", "report-agent", pane, s1, s2, s3, s4, s5, s6,
    "--state", session.busy and "working" or "idle", "--message", session.busy and "Thinking" or "Gior",
    "--agent-session-id", session.id)
  report_title(session.title)
end

for _, kind in ipairs({ "session.started", "session.closed", "session.updated", "turn.started", "turn.finished" }) do
  gior.on(kind, refresh)
end
gior.on("app.quit", release)
