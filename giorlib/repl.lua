local help,names,docs=...
local api=helpers(function() return help end,docs)
for _,name in ipairs(names) do
  api[name]=function(...) return _host('plugin',name,...) end
end
for name,fn in pairs(api) do
  if name~='io.write' then _G[name]=fn end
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
io.write=api['io.write']
