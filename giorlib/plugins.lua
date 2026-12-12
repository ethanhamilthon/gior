local home, plugins, session, clientNames, source, help = ...
local builtin = helpers(function() return help end)
print=function(...) local t={} for i=1,select('#',...) do t[i]=tostring(select(i,...)) end _host('log',table.concat(t,'\t')) end
local hooks, funcs, sections, pickers = {}, {}, {}, {}
package.path = home .. '/?.lua;' .. home .. '/plugins/?/init.lua;' .. package.path
local gior = {home=home,plugins=plugins}
function gior.update(patch)
  assert(session, 'no active session')
  assert(type(patch)=='table','expected session patch')
  local fields={provider=true,model=true,effort=true,title=true}
  local values={}
  for k,v in pairs(patch) do
    assert(fields[k], 'unknown session field: '..tostring(k))
    assert(type(v)=='string' and v:find('%S'), 'expected nonempty '..k)
    values[k]=v
  end
  session=_host('update',values)
end
function gior.session() return session end
function gior.log(s) _host('log', tostring(s)) end
function gior.system(s) table.insert(sections, s) end
function gior.on(kind, fn)
  hooks[kind] = hooks[kind] or {}
  table.insert(hooks[kind], fn)
end
function gior.pick(fn) table.insert(pickers, fn) end
function gior.repl_function(name, fn) funcs[name]=fn end
function gior.wrap(name, fn)
  local previous = funcs[name] or builtin[name]
  assert(previous, 'unknown REPL function: '..tostring(name))
  assert(type(fn)=='function', 'expected middleware function')
  funcs[name] = function(...) return fn(previous, ...) end
end
function gior.load(name)
  local ok, err = pcall(dofile, home .. '/plugins/' .. name .. '/init.lua')
  if not ok then gior.log(err) end
end
function notify(info,kind,event)
  session=info
  local function dispatch(name)
  for _,fn in ipairs(hooks[name] or {}) do
    local ok,err=pcall(fn,event)
    if not ok then gior.log(err) end
  end
end
  dispatch(kind)
  if kind:match('^update%.') then dispatch('update.*') end
end
function collect()
  local result={}
  for _,fn in ipairs(pickers) do
    local ok,items=pcall(fn)
    if ok then for k,v in pairs(items or {}) do result[k]=v end else gior.log(items) end
  end
  return result
end
function invoke(name,...) return funcs[name](...) end
package.loaded.gior = gior
local client = {}
for _, name in ipairs(clientNames) do
  client[name] = function(...) return _host('client', name, ...) end
end
package.loaded.client = client
if source ~= '' then
  local bootstrap = assert(load(source, '=Options.Lua', 't'))
  bootstrap()
end
local path=home .. '/init.lua'
local file=io.open(path,'r')
if file then file:close(); dofile(path) else for _,name in ipairs(plugins) do gior.load(name) end end
local names={}
for name in pairs(funcs) do names[#names+1]=name end
table.sort(names)
for _,name in ipairs(names) do
  if not builtin[name] then help=help..'\nPlugin function: '..name end
end
return {system=table.concat(sections,'\n\n'), names=names, help=help}
