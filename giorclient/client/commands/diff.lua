local g,client=require('gior'),require('client')
g.command(function()
  local files=client.session_changes()
  if #files==0 then return client.notify('No changes in this session') end
  table.sort(files,function(a,b) return a.name<b.name end)
  local labels={}
  for i,f in ipairs(files) do
    labels[i]=('+%d -%d  %s'):format(f.added,f.removed,f.name)
  end
  local i=client.pick('Changed files ('..#files..')',labels)
  if not i then return end
  local patch=client.session_changes(files[i].id)
  if not patch then return client.notify('File no longer changed') end
  client.pin('diff',patch)
end,{ns='__builtin',name='diff',desc='Review file changes in this session'})
