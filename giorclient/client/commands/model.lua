local g,client=require('gior'),require('client')
local load_models=require('commands.catalog')
local function choose(provider,refresh)
  local models=load_models(provider,refresh)
  if #models==0 then return client.render('No models available. Use `/connect`.') end
  local labels={}
  for i,m in ipairs(models) do labels[i]=m.provider..' · '..m.name end
  labels[#labels+1]='Refresh models'
  local i=client.pick('Select model',labels)
  if not i then return end
  if i==#labels then return choose(provider,true) end
  local m=models[i]
  g.session.update{provider=m.provider,model=m.id}
  client.render('Model changed to **'..m.name..'**')
end
g.command(choose,{ns='__builtin',name='model',desc='Switch model'})
return choose
