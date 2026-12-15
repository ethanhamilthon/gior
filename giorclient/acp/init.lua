local shared=require('__builtin-client')
local g,client=require('gior'),require('client')
-- Only use manual context limits, never values from the discovery cache.
local limits={}
for _,p in ipairs(g.provider.list()) do
  for id,m in pairs(p.models or {}) do
    if m.context then limits[#limits+1]={provider=p.name,id=id,context=m.context} end
  end
end
local models=shared.models()
client.acp_settings(shared.efforts,#models>0 and models or nil,#limits>0 and limits or nil)
g.command(function() g.session.update(client.acp_settings()) end,
          {ns='__builtin',name='acp-config',desc='Apply ACP session settings'})
g.command(function()
  local s=g.session.get()
  client.render(('**%s · %s** — effort: %s'):format(s.provider,s.model,s.effort~='' and s.effort or 'none'))
end,{ns='acp',name='status',desc='Show the current Gior model and reasoning effort'})

g.command(function()
  local u=g.session.get().usage
  client.render(('Session tokens: %d input, %d output, %d cached'):format(u.input,u.output,u.cached))
end,{ns='acp',name='usage',desc='Show session token usage'})
