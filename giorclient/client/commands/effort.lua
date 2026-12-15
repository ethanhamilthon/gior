local g,client=require('gior'),require('client')
local options={'none','low','medium','high','xhigh','max'}
g.command(function()
  local i=client.pick('Reasoning effort',options)
  if not i then return end
  g.session.update{effort=options[i]}
  client.render('Reasoning effort set to **'..options[i]..'**')
end,{ns='__builtin',name='effort',desc='Reasoning effort'})
return options
