local g,client=require('gior'),require('client')
local function choose(provider)
  local models,errors=g.models(provider)
  for name,msg in pairs(errors) do client.render(name..': '..msg) end
  if #models==0 then return client.render('No models available. Use `/connect`.') end
  local labels={}
  for i,m in ipairs(models) do labels[i]=m.provider..' · '..m.name end
  local i=client.pick('Select model',labels)
  if not i then return end
  local m=models[i]
  g.session.update{provider=m.provider,model=m.id}
  client.render('Model changed to **'..m.name..'**')
end
g.command(choose,{ns='__builtin',name='model',desc='Switch model'})
return choose
