local help,names,docs,exclude=...
local hidden={}
for _,name in ipairs(exclude) do hidden[name]=true end
if hidden.read or hidden.write then hidden.edit=true end
local api=helpers(function() return help end,docs,hidden)
for name in pairs(hidden) do assert(api[name], 'unknown builtin: '..name) end
for _,name in ipairs(names) do
  api[name]=function(...) return _host('plugin',name,...) end
end
local available={}
for name,fn in pairs(api) do
  if not hidden[name] and name~='io.write' then
    _G[name]=fn
    available[#available+1]=name
  end
end
-- Format in the REPL: functions, cycles and userdata cannot cross the bridge.
function print(...)
  local parts={}
  for i=1,select('#',...) do
    local v=select(i,...)
    if type(v)=='table' then
      local ok,json=pcall(_host,'json',v)
      parts[i]=ok and json or tostring(v)
    else parts[i]=tostring(v) end
  end
  return api.print(table.unpack(parts))
end
if hidden.print then print=nil end
-- Helpers capture the bridge lexically; never expose it or Lua's registry.
_G._host=nil
os,io,debug,package,require,load,loadfile,dofile,warn=nil,nil,nil,nil,nil,nil,nil,nil,nil
table.sort(available)
return table.concat(available,', ')
