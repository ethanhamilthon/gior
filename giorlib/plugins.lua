local exports,refs,commands={},{},{}
local pending
local function print(...)
  local a={};for i=1,select('#',...) do a[i]=tostring(select(i,...)) end
  io.stderr:write(table.concat(a,'\t'),'\n')
end
local function initialize(pkg,files,methods)
  local initializing=true
  local registrations,functions={},{}
  local function register(kind,name,fn)
    assert(initializing,'registration outside package init')
    assert(type(name)=='string' and #name>0 and type(fn)=='function')
    local id=#refs+#functions+1
    functions[#functions+1]=fn
    local r={kind=kind,name=name,id=id}
    registrations[#registrations+1]=r
    return r
  end
local g={session={},data={},provider={}}
function g.fn(name,fn) register('fn',name,fn) end
function g.on(name,fn) register('on',name,fn) end
function g.instruction(name,v)
  assert(initializing)
  if type(v)=='string' then register('instruction',name,function() return v end)
  elseif v==nil then register('remove',name,function() end)
  else register('instruction',name,v) end
end
function g.skill(s)
  assert(initializing and type(s.name)=='string' and type(s.body)=='string' and type(s.desc)=='string')
  registrations[#registrations+1]={kind='skill',name=s.name,desc=s.desc,body=s.body}
end
for group,names in pairs({session={'get','list','update'},provider={'create','update','delete','list'},data={'get','list','update'}}) do
  for _,name in ipairs(names) do g[group][name]=bind('api',group..'.'..name) end
end
g.llm=bind('api','llm'); g.models=bind('api','models');g.log=bind('api','log')
  function g.command(fn,o)
    for _,k in ipairs{'ns','name','desc'} do
      assert(type(o[k])=='string' and #o[k]>0,'missing command '..k)
    end
    local r=register('command',o.name,fn)
    r.ns,r.desc=o.ns,o.desc
  end
  function g.commands()
    local out={}
    for i,c in ipairs(commands) do out[i]=copy(c) end
    return out
  end
  local client={}
  for _,name in ipairs(methods) do client[name]=bind('module',name) end
  local loaded={gior=g,client=client}
  local env=copy(_G)
  env._G,env.print,env.package,env._host=env,print,copy(package),nil
  env.dispatch,env.schedule,env.commit=nil,nil,nil
  env.package.loaded=loaded
  local loading={}
  function env.require(name)
    if loaded[name]~=nil then return loaded[name] end
    if not files[name] then
      assert(exports[name]~=nil,'module not found: '..name)
      return exports[name]
    end
    assert(not loading[name],'cyclic require: '..name)
    loading[name]=true
    local value=assert(load(files[name],'@'..pkg..'/'..name,'t',env))(name)
    loading[name]=nil
    if value==nil then value=true end
    loaded[name]=value
    return value
  end
  assert(files.init,'missing init')
  local value=env.require('init')
  initializing=false
  pending=function()
    exports[pkg]=value
    for _,fn in ipairs(functions) do refs[#refs+1]=fn end
    for _,r in ipairs(registrations) do
      if r.kind=='command' then
        local pos=#commands+1
        for i,c in ipairs(commands) do if c.ns==r.ns and c.name==r.name then pos=i;break end end
        commands[pos]={ns=r.ns,name=r.name,desc=r.desc,run=refs[r.id]}
      end
    end
  end
  return registrations
end
function commit() pending(); pending=nil end
function dispatch(id,...)
  if id==0 then return initialize(...) end
  return refs[id](...)
end
