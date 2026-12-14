local host=_host
_host=nil
os,io,debug,package,require,load,loadfile,dofile,warn=nil,nil,nil,nil,nil,nil,nil,nil,nil
function print(...)
  local parts={}
  for i=1,select('#',...) do
    local v=select(i,...)
    if type(v)=='table' then
      local ok,json=pcall(host,'json',v)
      parts[i]=ok and json or tostring(v)
    else parts[i]=tostring(v) end
  end
  host('print',table.concat(parts,'\t'))
end
function skill(name) return host('skill',name) end
local previous={}
function _refresh(names)
  for k in pairs(previous) do _G[k]=nil end
  previous={}
  for _,name in ipairs(names) do
    previous[name]=true
    _G[name]=function(...)
      local values=host('call',name,...)
      local t={};for i=1,values.n do t[i]=values[tostring(i)] end
      return table.unpack(t,1,values.n)
    end
  end
end
