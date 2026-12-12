-- Rex Program Status Protocol (OSC 7501), one record per Gior session.
local gior = require("gior")
gior.docs("rex", "Inside Rex, Gior publishes session title and lifecycle through OSC 7501 to the controlling terminal.")
local block = os.getenv("REX_BLOCK")
if not block or block == "" then return end

-- Rex expects padded base64 for text fields, not raw terminal input.
local alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
local function base64(text)
  local out = {}
  for i = 1, #text, 3 do
    local a, b, c = text:byte(i, i + 2)
    local bits = (a << 16) | ((b or 0) << 8) | (c or 0)
    for shift = 18, 0, -6 do
      local index = ((bits >> shift) & 63) + 1
      out[#out + 1] = alphabet:sub(index, index)
    end
    if not c then out[#out] = "=" end
    if not b then out[#out - 1] = "=" end
  end
  return table.concat(out)
end

-- Keep escape sequences out of redirected output and JSON-RPC.
local function send(id, fields)
  local tty = io.open("/dev/tty", "w")
  if not tty then return end
  tty:write("\27]7501;id=gior/", id, ":", fields, "\27\\")
  tty:close()
end

local results = { completed = "done", failed = "error" }
local messages = { idle = "Gior", working = "Thinking", done = "Task completed", error = "Task failed" }
local states = {}

local function refresh(event)
  local session = gior.session()
  if not session then return end
  -- Keep the result visible across title updates until the next turn.
  if event.kind == "turn.finished" then
    states[session.id] = results[event.text]
  elseif event.kind ~= "update.title" then
    states[session.id] = nil
  end
  local state = states[session.id] or (session.busy and "working" or "idle")
  local fields = "app=gior:state=" .. state .. ":msg=" .. base64(messages[state])
  if session.title and session.title ~= "" then
    fields = fields .. ":title=" .. base64(session.title)
  end
  send(session.id, fields)
end

local function release(event)
  states[event.session_id] = nil
  send(event.session_id, "state=clear")
end

for _, kind in ipairs({ "session.started", "update.title", "turn.started", "turn.finished" }) do
  gior.on(kind, refresh)
end
gior.on("session.closed", release)
gior.on("app.quit", release)
