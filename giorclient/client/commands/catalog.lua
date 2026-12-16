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
        client.notify(p.name..': '..errors[p.name])
        list=g.data.get(key) or list
      elseif #list>0 then g.data.update(key,list)
      else g.data.update(key,nil) end
    end
    for _,m in ipairs(list) do models[#models+1]=m end
  end
  return models
end
return load_models
