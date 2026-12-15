local g,client=require('gior'),require('client')
local key='tui:tokens'
local function tokens()
  local t=g.data.get(key)
  if type(t)=='table' and not t[1] then return t end
  return {}
end
client.set_tokens(tokens())
g.command(function()
  local color=client.accent('Accent')
  if not color then return end
  if color=='custom' then
    repeat
      color=client.ask('Custom accent (#RRGGBB)')
      if not color then return end
    until color:match('^#%x%x%x%x%x%x$')
  end
  local t=tokens()
  t.accent=color:upper()
  g.data.update(key,t)
  client.set_tokens(t)
end,{ns='__builtin',name='accent',desc='Choose interface accent color'})
