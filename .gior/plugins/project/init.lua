local g, client = require('gior'), require('client')
g.instruction('project', function()
  return client.read('AGENTS.md')
end)
