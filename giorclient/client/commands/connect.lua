local g,client=require('gior'),require('client')
local protocols={'chat','responses','messages'}
local function configure(p)
  local name=p and p.name or client.ask('Provider name')
  if not name or name=='' then return end
  if not p then
    for _,v in ipairs(g.provider.list()) do
      if v.name==name then return client.render('Provider already exists') end
    end
  end
  local i=client.pick('Protocol',protocols)
  if not i then return end
  local url=client.ask(p and ('Base URL (empty to keep `'..p.url..'`)') or 'Base URL')
  if not url then return end
  if url=='' and p then url=p.url end
  local key=client.ask(p and 'API key (empty to keep on same URL)' or 'API key (optional)')
  if not key then return end
  if key=='' then key=nil end
  local save=p and g.provider.update or g.provider.create
  save{name=name,url=url,protocol=protocols[i],key=key}
  client.render('Saved **'..name..'**')
  require('commands.model')(name)
end
g.command(function()
  local providers=g.provider.list()
  if #providers==0 then return configure() end
  local names={'Add provider'}
  for _,p in ipairs(providers) do names[#names+1]=p.name end
  local i=client.pick('Providers',names)
  if not i then return end
  if i==1 then return configure() end
  local p=providers[i-1]
  local action=client.pick(p.name,{'Choose model','Edit','Delete'})
  if action==1 then require('commands.model')(p.name)
  elseif action==2 then configure(p)
  elseif action==3 and client.pick('Delete '..p.name..'?',{'No','Yes'})==2 then
    g.provider.delete(p.name)
    client.render('Deleted **'..p.name..'**')
  end
end,{ns='__builtin',name='connect',desc='Manage providers'})
