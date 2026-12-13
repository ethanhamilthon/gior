local gior = require('gior')
local info = require('client').info
local cwd = gior.session().cwd
gior.on('turn.started', function() info('reset') end)
for _,name in ipairs({'read','write','edit','sh','grep','view','docs','ls','glob','append','remove','encode_json','decode_json'}) do
  gior.wrap(name, function(next, ...)
    local arg = ...
    if name == 'encode_json' or name == 'decode_json' then arg = '' end
    if name == 'ls' and arg == nil then arg = '.' end
    info('start', name, type(arg)=='string' and arg or '', cwd)
    local ok, result = pcall(next, ...)
    info('finish', ok)
    if not ok then error(result, 0) end
    return result
  end)
end
