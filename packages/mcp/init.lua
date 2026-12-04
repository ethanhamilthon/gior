return function(opts)
  local t = require("tuse")
  local M = { servers = {}, order = {} }

  local json = require("codec")

  ---------------------------------------------------------------- transport
  local function shq(s) return "'" .. tostring(s):gsub("'", "'\\''") .. "'" end

  local function post(srv, msg)
    local body = os.tmpname()
    local hdr = os.tmpname()
    local f = assert(io.open(body, "w")); f:write(json.encode(msg)); f:close()
    local cmd = { "curl -sS -N --max-time", shq(assert(tonumber(srv.timeout or 110))), "-X POST", shq(srv.url),
      "-H 'Content-Type: application/json'", "-H 'Accept: application/json, text/event-stream'",
      "-D", shq(hdr), "--data-binary", "@" .. shq(body) }
    if srv.session then cmd[#cmd + 1] = "-H " .. shq("Mcp-Session-Id: " .. srv.session) end
    if srv.protocol then cmd[#cmd + 1] = "-H " .. shq("MCP-Protocol-Version: " .. srv.protocol) end
    for k, v in pairs(srv.headers or {}) do cmd[#cmd + 1] = "-H " .. shq(k .. ": " .. v) end
    local r = t.host.sh(table.concat(cmd, " "))
    local hf <close> = assert(io.open(hdr))
    local h = hf:read("a")
    os.remove(body); os.remove(hdr)
    if not r.ok then error("mcp " .. srv.name .. ": curl failed: " .. r.out, 0) end
    local status = tonumber(h:match("HTTP/[%d.]+ (%d+)") or 0)
    local sid = h:match("\n[Mm][Cc][Pp]%-[Ss]ession%-[Ii][Dd]:%s*([^\r\n]+)")
    if sid then srv.session = sid end
    return status, h, r.out
  end

  local function parse(out, headers, id)
    local msgs = {}
    if (headers:lower():match("content%-type:%s*([^\r\n;]+)") or "") == "text/event-stream" then
      local data = {}
      for line in (out .. "\n\n"):gmatch("([^\n]*)\n") do
        line = line:gsub("\r$", "")
        if line == "" then
          if #data > 0 then msgs[#msgs + 1] = json.decode(table.concat(data, "\n")) end
          data = {}
        else
          local d = line:match("^data: ?(.*)")
          if d then data[#data + 1] = d end
        end
      end
    elseif out:match("%S") then
      local v = json.decode(out)
      if v[1] then msgs = v else msgs = { v } end
    end
    for _, m in ipairs(msgs) do
      if m.id == id then return m end
    end
  end

  local next_id = 0
  local function rpc(srv, method, params, notify)
    local msg = { jsonrpc = "2.0", method = method, params = params }
    if not notify then next_id = next_id + 1; msg.id = next_id end
    local status, h, out = post(srv, msg)
    if notify then return end
    if status >= 400 then return nil, status, out end
    local m = parse(out, h, msg.id)
    if not m then error("mcp " .. srv.name .. ": no response to " .. method .. " (HTTP " .. status .. "): " .. out:sub(1, 500), 0) end
    if m.error then error("mcp " .. srv.name .. ": " .. (m.error.message or json.encode(m.error)), 0) end
    return m.result, status
  end

  local function connect(srv)
    srv.session, srv.protocol = nil, nil
    local res, status, out = rpc(srv, "initialize", {
      protocolVersion = "2025-06-18",
      capabilities = {},
      clientInfo = { name = "tuse", version = "0.1" },
    })
    if not res then error("mcp " .. srv.name .. ": initialize failed (HTTP " .. status .. "): " .. (out or ""), 0) end
    srv.protocol = res.protocolVersion
    srv.info = res.serverInfo
    srv.instructions = res.instructions
    srv.ready = true
    rpc(srv, "notifications/initialized", nil, true)
  end

  local function request(name, method, params)
    local srv = M.servers[name] or error("mcp: unknown server '" .. tostring(name) .. "'", 0)
    if not srv.ready then connect(srv) end
    local res, status, out = rpc(srv, method, params)
    if not res and status == 404 and srv.session then -- session expired
      connect(srv)
      res, status, out = rpc(srv, method, params)
    end
    if not res then error("mcp " .. name .. ": " .. method .. " failed (HTTP " .. status .. "): " .. (out or ""), 0) end
    return res
  end

  ---------------------------------------------------------------- API
  function M.add(name, url, opts)
    opts = opts or {}
    if not M.servers[name] then M.order[#M.order + 1] = name end
    M.servers[name] = { name = name, url = url, headers = opts.headers, timeout = opts.timeout }
  end

  local function tools(name)
    local list, cursor = {}, nil
    repeat
      local res = request(name, "tools/list", cursor and { cursor = cursor } or nil)
      for _, tool in ipairs(res.tools or {}) do list[#list + 1] = tool end
      cursor = res.nextCursor
    until not cursor
    return list
  end

  local function call(name, tool, args)
    local a = args or {}
    if next(a) == nil then a = setmetatable({}, { __object = true }) end
    local res = request(name, "tools/call", { name = tool, arguments = a })
    local texts = {}
    for _, c in ipairs(res.content or {}) do
      if c.type == "text" then texts[#texts + 1] = c.text
      elseif c.type == "resource" and c.resource then texts[#texts + 1] = c.resource.text or c.resource.uri
      else texts[#texts + 1] = "[" .. tostring(c.type) .. "]" end
    end
    local text = table.concat(texts, "\n")
    if res.isError then error("mcp " .. name .. "." .. tool .. ": " .. text, 0) end
    local structured = res.structuredContent
    if structured == nil then
      local ok, v = pcall(json.decode, text)
      if ok and type(v) == "table" then structured = v end
    end
    return structured ~= nil and structured or text, text
  end

  t.define.mcp = {
    -- list configured servers
    servers = function()
      local out = {}
      for _, n in ipairs(M.order) do out[#out + 1] = { name = n, url = M.servers[n].url } end
      return out
    end,
    -- connect and return server instructions + tools {name, description, inputSchema}
    tools = function(name)
      local list = tools(name)
      return { instructions = M.servers[name].instructions, tools = list }
    end,
    -- call a tool; returns decoded JSON (structuredContent or text parsed as JSON) or plain text, plus raw text
    call = call,
    -- raw JSON-RPC request (prompts/list, resources/read, ...)
    request = request,
    json = { encode = json.encode, decode = json.decode },
  }

  t.command.mcp = {
    desc = "Show MCP servers and their tools",
    run = function()
      local lines = {}
      for _, n in ipairs(M.order) do
        local ok, list = pcall(tools, n)
        if ok then
          local names = {}
          for _, tool in ipairs(list) do names[#names + 1] = tool.name end
          lines[#lines + 1] = n .. " (" .. M.servers[n].url .. "): " .. table.concat(names, ", ")
        else
          lines[#lines + 1] = n .. " (" .. M.servers[n].url .. "): " .. tostring(list)
        end
      end
      t.info(#lines > 0 and table.concat(lines, "\n") or "no MCP servers")
    end,
  }

  function M.prompt()
    if #M.order == 0 then return "" end
    return "\n# MCP servers\nServers: " .. table.concat(M.order, ", ") .. [[.
  Use them from `lua`:
  - `mcp.tools(server)` -> `{instructions, tools = {{name, description, inputSchema}}}`. Read it before the first call.
  - `mcp.call(server, tool, args)` -> decoded JSON result (or text), raw text. Errors are Lua errors.
  - `mcp.request(server, method, params)` for raw JSON-RPC; `mcp.json.encode/decode`.
  ]]
  end
  for name, server in pairs(opts.servers or {}) do
    M.add(name, server.url, server)
  end
  t.system = t.system .. M.prompt()
end
