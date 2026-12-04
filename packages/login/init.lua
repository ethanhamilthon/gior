return function(opts)
  local t = require("tuse")
  local helper = t.paths.config:match("^(.*[/])") or "./"
  helper = helper .. "packages/login/cpa.sh"
  local function run(action, id)
    local r = t.host.sh([[exec bash "$HELPER" "$ACTION" "$PPID" "$ACCOUNT"]], {
      env = {HELPER = helper, ACTION = action, ACCOUNT = id or ""}, timeout = 330,
    })
    assert(r.ok, r.out ~= "" and r.out or "CLIProxyAPI operation failed")
    return r.out
  end
  local started = false
  t.on("session_start", function()
    if not started then run("start"); started = true end
  end)
  t.on("session_end", function(e) if e.reason == "exit" then run("finish") end end)
  t.command.login = function()
    local id = t.pick({"codex", "claude", "copilot", "antigravity", "kimi", "kimi-ai", "xai"}, {title = "Sign in with CLIProxyAPI"})
    if not id then return end
    local settings = run("setup")
    local base, key = settings:match('{"base":"([^"]+)","key":"(%x+)"}')
    assert(base and key, "Invalid local proxy settings")
    local name = opts.provider or "clip"
    local existing = t.provider[name]
    assert(not existing or existing.base_url == base, "Provider already points to another endpoint: " .. name)
    local log = id == "codex" and "login.log" or id .. "-login.log"
    t.info("Complete sign-in in your browser. For the URL or device code see " .. (os.getenv("TUSE_HOME") or os.getenv("HOME") .. "/.tuse") .. "/cpa/" .. log)
    run("login", id)
    t.provider[name] = {base_url = base, api_key = key}
    t.info("Signed in. Pick a model from " .. name .. " with /models.")
  end
end
