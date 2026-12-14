local files, modules = ...
local refs, registrations, threads = {}, {}, {}
-- Keep stdout reserved for transports and TUI rendering.
function print(...)
  local a={}
  for i=1,select('#',...) do a[i]=tostring(select(i,...)) end
  io.stderr:write(table.concat(a,'\t'),'\n')
end
local initializing = true
local function register(kind,name,fn)
  assert(initializing, 'registration outside package init')
  assert(type(name)=='string' and #name>0 and type(fn)=='function')
  local id = #refs+1
  refs[id]=fn
  registrations[#registrations+1]={kind=kind,name=name,id=id}
  return id
end
local function pack(...)
  local t={}
  for i=1,select('#',...) do t[tostring(i)]=select(i,...) end
  t.n=select('#',...)
  return t
end
local function request(op,...)
  local response=coroutine.yield({op=op,args=pack(...)})
  if response.error then error(response.error,2) end
  if response.values then
    local out={}
    for i=1,response.values.n do out[i]=response.values[tostring(i)] end
    return table.unpack(out,1,response.values.n)
  end
  return response.value
end
local function bind(op,name)
  return function(...) return request(op,name,...) end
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
g.call=setmetatable({},{__index=function(_,key) return bind('call',key) end})
for group,names in pairs({session={'get','list','update'},provider={'create','update','delete','list'},data={'get','list','update'}}) do
  for _,name in ipairs(names) do g[group][name]=bind('api',group..'.'..name) end
end
g.llm=bind('api','llm'); g.models=bind('api','models');g.log=bind('api','log')
package.loaded.gior=g
for name,methods in pairs(modules) do
  local m={}
  for _,method in ipairs(methods) do m[method]=bind('module',name..'.'..method) end
  package.loaded[name]=m
end
local loading={}
function require(name)
  if package.loaded[name] then return package.loaded[name] end
  assert(not loading[name],'cyclic require: '..name)
  local path=name:gsub('%.','/')
  local file=files[path..'.lua'] and path..'.lua' or path..'/init.lua'
  assert(files[file],'module not found: '..name)
  loading[name]=true
  local result=assert(load(files[file],'@'..file,'t'))(name)
  loading[name]=nil
  package.loaded[name]=result==nil or result
  return package.loaded[name]
end
function schedule(key,id,input)
  if id==-1 then threads[key]=nil;return end
  if id then
    local fn=refs[id] or function()
      assert(load(assert(files['init.lua'],'missing init.lua'),'@init.lua','t'))()
      initializing=false
      return registrations
    end
    threads[key]=coroutine.create(function()
      local a={};for i=1,input.n do a[i]=input[tostring(i)] end
      return pack(fn(table.unpack(a,1,input.n)))
    end)
  end
  local co=threads[key]
  local ok,result=coroutine.resume(co,input)
  if not ok then threads[key]=nil;error(result) end
  if coroutine.status(co)=='dead' then threads[key]=nil;return {done=result} end
  return result
end
_host=nil
