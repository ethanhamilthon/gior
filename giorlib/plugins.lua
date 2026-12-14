local home, plugins, clientNames, source, help, core, disabled = ...
local docs, status = {}, {}
for _,name in ipairs(plugins) do status[name]='skipped' end
local builtin, reserved = helpers(function() return help end, docs)
print=function(...) local t={} for i=1,select('#',...) do t[i]=tostring(select(i,...)) end _host('log',table.concat(t,'\t')) end
local hooks, funcs, sections, mention_sources = {}, {}, {}, {}
package.path = home .. '/?.lua;' .. home .. '/plugins/?/init.lua;' .. package.path
local gior = {home=home,plugins=plugins,builtin=builtin}
local builders = {}
local function registering() assert(builders,'registration is closed') end
function gior.snapshot_docs(fn) registering(); table.insert(builders,fn) end
function gior.docs(name,text)
  assert(docs,'documentation registration is closed')
  assert(type(name)=='string' and name:find('%S'), 'expected nonempty documentation name')
  assert(type(text)=='string' and text:find('%S'), 'expected nonempty documentation text')
  assert(not reserved[name] and not docs[name], 'duplicate documentation topic: '..name)
  docs[name]=text
end
function gior.providers() return _host('providers') end
function gior.llm(prompt, opts)
  assert(type(prompt)=='string', 'expected string prompt')
  if opts==nil then opts={} end
  assert(type(opts)=='table', 'expected options table')
  local allowed={provider=true,model=true,effort=true,system=true}
  for k,v in pairs(opts) do
    assert(allowed[k] and type(v)=='string', 'invalid completion option')
  end
  local current=gior.session() or {}
  local provider=opts.provider or current.provider
  local model,effort=opts.model,opts.effort
  if model==nil then
    assert(provider==current.provider, 'model required when switching providers')
    model=current.model
    effort=effort or current.effort
  end
  return _host('llm',prompt,{provider=provider,model=model,effort=effort,system=opts.system})
end
function gior.update(patch)
  assert(gior.session(), 'no active session')
  assert(type(patch)=='table','expected session patch')
  local fields={provider=true,model=true,effort=true,title=true,if_title=true}
  local values={}
  for k,v in pairs(patch) do
    assert(fields[k], 'unknown session field: '..tostring(k))
    assert(type(v)=='string' and v:find('%S'), 'expected nonempty '..k)
    values[k]=v
  end
  _host('update',values)
end
function gior.session() return _host('session') end
function gior.log(s) _host('log', tostring(s)) end
function gior.system(s) registering(); table.insert(sections, s) end
function gior.on(kind, fn)
  registering()
  hooks[kind] = hooks[kind] or {}
  table.insert(hooks[kind], fn)
end
function gior.mentions(fn) registering(); table.insert(mention_sources, fn) end
function gior.fn(name, fn) registering(); funcs[name]=fn end
function gior.wrap(name, fn)
  registering()
  local previous = funcs[name] or builtin[name]
  assert(previous, 'unknown REPL function: '..tostring(name))
  assert(type(fn)=='function', 'expected middleware function')
  funcs[name] = function(...) return fn(previous, ...) end
end
function gior.load(name)
  if disabled then return end
  registering()
  local ok, err = pcall(dofile, home .. '/plugins/' .. name .. '/init.lua')
  status[name]=ok and 'loaded' or 'failed'
  if not ok then gior.log(err) end
end
function notify(event)
  local kind=event.kind
  local function dispatch(name)
    for _,fn in ipairs(hooks[name] or {}) do
      local ok,err=pcall(fn,event)
      if not ok then gior.log(err) end
    end
  end
  dispatch(kind)
  if kind:match('^update%.') then dispatch('update.*') end
end
function collect_mentions()
  local result={}
  for _,fn in ipairs(mention_sources) do
    local ok,items=pcall(fn)
    if ok then for k,v in pairs(items or {}) do result[k]=v end else gior.log(items) end
  end
  return result
end
function invoke(name,...) return funcs[name](...) end
package.loaded.gior = gior
assert(load(core, '=self.lua', 't'))(gior)
local client = {}
for _, name in ipairs(clientNames) do
  client[name] = function(...) return _host('client', name, ...) end
end
package.loaded.client = client
if source ~= '' then
  local bootstrap = assert(load(source, '=Options.Lua', 't'))
  bootstrap()
end
if not disabled then
local path=home .. '/init.lua'
local file=io.open(path,'r')
if file then file:close(); dofile(path) else for _,name in ipairs(plugins) do gior.load(name) end end
end
local pending=builders
builders=nil
for _,fn in ipairs(pending) do
  local copy={}
  for k,v in pairs(status) do copy[k]=v end
  local ok,err=pcall(fn,copy)
  if not ok then gior.log(err) end
end
local snapshot=docs
docs=nil
local names={}
for name in pairs(funcs) do names[#names+1]=name end
table.sort(names)
for _,name in ipairs(names) do
  if not builtin[name] then help=help..'\nPlugin function: '..name end
end
return {system=table.concat(sections,'\n\n'), names=names, help=help, docs=snapshot,status=status}
