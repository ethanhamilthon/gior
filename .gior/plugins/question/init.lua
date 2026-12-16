local g, client = require('gior'), require('client')

g.fn('question', function(title, opts)
  local choices = {table.unpack(opts)}
  choices[#choices + 1] = 'Own answer...'

  local i = client.pick(title, choices)
  if not i then return nil end
  if i == #choices then return client.ask(title) end
  return choices[i]
end)

g.instruction('question', 'question(title, opts) asks the user to choose from a list of strings or enter their own answer. Returns the answer string or nil on cancellation.')
