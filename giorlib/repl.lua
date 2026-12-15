local sessions={}
local function environment()
  local env={}
  for _,k in ipairs{'assert','error','ipairs','next','pairs','pcall','rawequal','rawget','rawlen','rawset','select','setmetatable','tonumber','tostring','type','xpcall','_VERSION'} do env[k]=_G[k] end
  for _,k in ipairs{'string','math','table','utf8','coroutine'} do env[k]=copy(_G[k]) end
  env._G=env
  env.getmetatable=function(t) if type(t)=='table' then return getmetatable(t) end end
  env.skill=bind('skill','skill')
  for _,name in ipairs{'drop','drop_images','recover'} do env[name]=bind('context',name) end
  function env.print(...)
    local parts={}
    for i=1,select('#',...) do
      local v=select(i,...)
      if type(v)=='table' then
        local ok,json=pcall(request,'json','json',v)
        parts[i]=ok and json or tostring(v)
      else parts[i]=tostring(v) end
    end
    request('print','print',table.concat(parts,'\t'))
  end
  return env
end
function refresh(id,names,reset)
  local s=sessions[id]
  if reset or not s then s={env=environment(),previous={}};sessions[id]=s end
  for k in pairs(s.previous) do rawset(s.env,k,nil) end
  s.previous={}
  for _,name in ipairs(names) do
    s.previous[name]=true
    rawset(s.env,name,bind('call',name))
  end
end
function dispatch(id,code)
  assert(load(code,'=agent','t',sessions[id].env))()
end
