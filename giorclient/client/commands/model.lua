local g,client=require('gior'),require('client')
local function load_models(provider,refresh)
  local models={}
  local providers=provider and provider~='' and {{name=provider}} or g.provider.list()
  for _,p in ipairs(providers) do
    local key='giorclient:models:'..p.name
    local list=not refresh and g.data.get(key)
    if not list then
      local errors
      list,errors=g.models(p.name)
      if errors[p.name] then
        client.render(p.name..': '..errors[p.name])
        list=g.data.get(key) or list
      elseif #list>0 then g.data.update(key,list)
      else g.data.update(key,nil) end
    end
    for _,m in ipairs(list) do models[#models+1]=m end
  end
  return models
end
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
