local g,client=require('gior'),require('client')
local rows={}
for _,p in ipairs(g.provider.list()) do
  for id,m in pairs(p.models or {}) do
    local priced=m.price and m.price.input~=nil and m.price.output~=nil
    rows[#rows+1]={provider=p.name,id=id,context=m.context,priced=priced}
  end
end
client.set_model_info(rows)
