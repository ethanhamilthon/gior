-- Shared implementations: wrapped originals run locally in the plugin VM.
local _host = _host
local function helpers(help, extra, hidden)
  local api = {}
  local topics={
    read='read(path[, firstLine[, lineCount]]) -> string. Lines start at 1.',
    write='write(path, text) creates parents and overwrites. No implicit newline.',
    edit='edit(path, old, new[, count]) literal substitution. Default 1, 0 replaces all.',
    ls='ls(path=".") -> sorted entry names including dotfiles; directories end in /.',
    glob='glob(pattern) -> sorted working-directory relative file paths. *, ?, classes and **. Skips .git and symlinks.',
    append='append(path,data) creates parents and appends bytes without a newline.',
    remove='remove(path) deletes one file, symlink or empty directory. No wildcard expansion.',
    encode_json='encode_json(value) -> JSON text. {} is an object; decode_json("[]") makes an empty array.',
    decode_json='decode_json(text) -> Lua value. JSON null is decode_json("null"), not nil.',
    grep='grep(pattern,{path=".",glob="*",limit=200,ignore_case=false,context=0,before=n,after=n,files_only=false}) -> path:line:text or unique path array. Go regexp. path/glob accept lists; slash patterns relative to each root. before/after override context. Limit counts matches or files.',
    sh='sh(command, {cwd=".",timeout=120}) -> {out,err,code}. Each stream capped at 4 MiB (truncated=true). Timeout in seconds; returns partial output with timeout=true and code=124. No stdin.',
    view='view(path) attaches a local image to the tool response (max 2 MiB, 2800 px per side).',
    docs='print(docs()) lists helpers; print(docs("grep")) describes one.'
  }
  for name in pairs(hidden or {}) do topics[name]=nil end
  function api.docs(name)
    if hidden and hidden[name] then return 'Helper unavailable' end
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
    if not start and not limit then return _host('read',path) end
    return _host('read',path,assert(math.tointeger(start or 1)),assert(math.tointeger(limit or -1)))
  end
  local function write(path,data) _host('write',path,data) end
  api.read, api.write = read, write
  function api.edit(path,old,new,count)
    assert(type(new)=='string' and #old>0,'expected old and new text')
    local s,n=read(path):gsub(old:gsub('(%W)','%%%1'),function() return new end)
    assert(count==0 or n==(count or 1),'unexpected match count: '..n)
    write(path,s)
  end
  function api.ls(path) return _host('ls',path or '.') end
  function api.glob(pattern) return _host('glob',pattern) end
  function api.append(path,data) _host('append',path,data) end
  function api.remove(path) _host('remove',path) end
  function api.encode_json(value) return _host('json',value) end
  function api.decode_json(text) return _host('decode_json',text) end
  function api.sh(cmd,opts) return _host('sh',cmd,opts or {}) end
  function api.grep(pattern,opts) return _host('grep',pattern,opts or {}) end
  function api.view(path) _host('view',path) end
  function api.print(...) _host('print', table.concat({...}, '\t')) end
  api['io.write']=function(...) _host('writeout',table.concat({...})) end
  return api, topics
end
