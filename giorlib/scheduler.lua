local function pack(...)
  local t={}
  for i=1,select('#',...) do t[tostring(i)]=select(i,...) end
  t.n=select('#',...)
  return t
end
local function request(op,...)
  local response=coroutine.yield({op=op,args=pack(...)})
  if response.error then error(response.error,2) end
  if response.values then
    local out={}
    for i=1,response.values.n do out[i]=response.values[tostring(i)] end
    return table.unpack(out,1,response.values.n)
  end
  return response.value
end
local function bind(op,name)
  return function(...) return request(op,name,...) end
end
local threads={}
local function copy(src)
  local t={};for k,v in pairs(src) do t[k]=v end;return t
end
function schedule(key,id,input)
  if id==-1 then threads[key]=nil;return end
  if id then
    threads[key]=coroutine.create(function()
      local a={};for i=1,input.n do a[i]=input[tostring(i)] end
      return pack(dispatch(id,table.unpack(a,1,input.n)))
    end)
  end
  local co=threads[key]
  local ok,result=coroutine.resume(co,input)
  if not ok then threads[key]=nil;error(result) end
  if coroutine.status(co)=='dead' then threads[key]=nil;return {done=result} end
  if type(result)~='table' or not result.op then threads[key]=nil;error('unexpected yield') end
  return result
end
