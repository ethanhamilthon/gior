return function(opts)
  local t = require("tuse")

  local function env(key)
    local value = os.getenv(key)
    if value ~= "" then
      return value
    end
  end

  local function run(command, vars)
    return t.host.sh(command, { env = vars, timeout = 2 }).ok
  end

  local function herdr(pane)
    return function(state, title, renamed)
      local vars = { PANE = pane, TITLE = title, STATE = state }
      -- Herdr expresses completion as idle with a message, not as a native state.
      vars.NATIVE = ({ done = "idle", clear = "unknown" })[state] or state
      local ok =
        run([[herdr pane report-agent "$PANE" --source tuse --agent tuse --state "$NATIVE" --message "$STATE"]], vars)
      -- The Agents sidebar reads pane metadata, not the tab label.
      local metadata = [[herdr pane report-metadata "$PANE" --source tuse:title --agent tuse --applies-to-source tuse]]
      if state == "clear" then
        return run(metadata .. " --clear-title", vars) and ok
      elseif renamed then
        return run(metadata .. [[ --title "$TITLE"]], vars) and ok
      end
      return ok
    end
  end

  local function cmux(tab)
    local workspace = env("CMUX_WORKSPACE_ID")
    return function(state, title, renamed)
      local vars = { TAB = tab, WORKSPACE = workspace, TITLE = title, STATE = state }
      local title_ok = not renamed or run([[cmux rename-tab --tab "$TAB" --title "$TITLE"]], vars)
      local command = state == "clear" and "cmux clear-status tuse" or [[cmux set-status tuse "$STATE"]]
      if workspace then
        command = command .. [[ --workspace "$WORKSPACE"]]
      end
      local ok = run(command, vars)
      return title_ok and ok
    end
  end

  local alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
  local function base64(text)
    local out = {}
    for i = 1, #text, 3 do
      local a, b, c = text:byte(i, i + 2)
      local bits = (a << 16) | ((b or 0) << 8) | (c or 0)
      for n = 0, 3 do
        local index = ((bits >> (18 - n * 6)) & 63) + 1
        out[#out + 1] = ((n == 2 and not b) or (n == 3 and not c)) and "=" or alphabet:sub(index, index)
      end
    end
    return table.concat(out)
  end

  -- HerdrApp, Orca and Rex consume native program status from the current PTY.
  local function terminal(state, title, renamed)
    local frame = "\27]7501;state=" .. state .. ":app=tuse"
    if state == "blocked" then
      frame = frame .. ":kind=question"
    end
    if state ~= "clear" then
      frame = frame .. ":title=" .. base64(title)
    end
    frame = frame .. "\27\\"
    if renamed then
      frame = frame .. "\27]2;" .. title .. "\27\\"
    end
    local tty = io.open("/dev/tty", "w")
    if not tty then
      return false
    end
    local written = tty:write(frame)
    local closed = tty:close()
    return written and closed
  end

  local function backend()
    if env("HC_TERMINAL_ID") or env("ORCA_TERMINAL_HANDLE") or env("REX_BLOCK") then
      return terminal
    end
    local pane = env("HERDR_PANE_ID")
    if pane then
      return herdr(pane)
    end
    local tab = env("CMUX_TAB_ID") or env("CMUX_SURFACE_ID")
    if tab then
      return cmux(tab)
    end
    return terminal
  end

  if t.mode ~= "tui" then return end
  local publish = backend()
  local last
  local function report(state)
    local title = (t.session.title or ""):gsub("%c", " "):gsub("\194[\128-\159]", " ")
    if title == "" then title = "Tuse" end
    publish(state, title, state ~= "clear" and title ~= last)
    last = title
  end
  t.on("session_start", function() report("idle") end)
  t.on("user_message", function() report("working") end)
  t.on("agent_message", function(e) report(#e.spawn_list > 0 and "working" or "done") end)
  t.on("session_end", function() report("clear") end)
end
