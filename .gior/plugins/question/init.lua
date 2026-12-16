local g, client = require('gior'), require('client')

g.fn('question', function(title, opts)
  local choices = {table.unpack(opts)}
  choices[#choices + 1] = 'Own answer...'

  local i = client.pick(title, choices)
  if not i then return nil end
  local answer = choices[i]
  if i == #choices then answer = client.ask(title) end
  if answer ~= nil then
    client.render('`?:` ' .. title .. ' `->` ' .. answer)
  end
  return answer
end)

g.instruction('question', 'question(title, opts) asks the user to choose from a list of strings or enter their own answer. Returns the answer string or nil on cancellation.')
