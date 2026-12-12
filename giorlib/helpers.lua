-- Shared implementations: wrapped originals run locally in the plugin VM.
local function helpers(help, extra)
  local api = {}
  local topics={
    read='read(path[, firstLine[, lineCount]]) -> string. Lines start at 1.',
    write='write(path, text) creates parents and overwrites. No implicit newline.',
    edit='edit(path, old, new[, count]) literal substitution. Default 1, 0 replaces all.',
    grep='grep(pattern, {path=".",glob="*.go",limit=200,ignore_case=false,context=0}) -> path:line:text. Go regexp.',
    sh='sh(command, {cwd=".",timeout=120}) -> {out,err,code}. Timeout in seconds. No stdin.',
    view='view(path) attaches a local image to the tool response (max 2 MiB, 2800 px per side).',
    docs='print(docs()) lists helpers; print(docs("grep")) describes one.'
  }
  function api.docs(name)
    if not name then
      local index={}
      for key in pairs(topics) do index[#index+1]=key end
      for key in pairs(extra or {}) do index[#index+1]=key end
      table.sort(index)
      return help()..'\nTopics: '..table.concat(index, ', ')
    end
    return topics[name] or (extra and extra[name]) or ('No documentation for '..tostring(name))
  end
  local function read(path,start,limit)
    local s=_host('read',path)
    if not start and not limit then return s end
    start=start or 1
    local lines,i={},0
    for line in (s..'\n'):gmatch('(.-)\n') do
      i=i+1
      if i>=start then lines[#lines+1]=line end
      if limit and #lines>=limit then break end
    end
    return table.concat(lines,'\n')
  end
  local function write(path,data) _host('write',path,data) end
  api.read, api.write = read, write
  function api.edit(path,old,new,count)
    assert(type(new)=='string' and #old>0,'expected old and new text')
    local s,n=read(path):gsub(old:gsub('(%W)','%%%1'),function() return new end)
    assert(count==0 or n==(count or 1),'unexpected match count: '..n)
    write(path,s)
  end
  function api.sh(cmd,opts) return _host('sh',cmd,opts or {}) end
  function api.grep(pattern,opts) return _host('grep',pattern,opts or {}) end
  function api.view(path) _host('view',path) end
  function api.print(...) _host('print', table.concat({...}, '\t')) end
  api['io.write']=function(...) _host('writeout',table.concat({...})) end
  return api, topics
end
