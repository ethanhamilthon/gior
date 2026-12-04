local json = {}
local esc = { ['"'] = '\\"', ["\\"] = "\\\\", ["\b"] = "\\b", ["\f"] = "\\f", ["\n"] = "\\n", ["\r"] = "\\r", ["\t"] = "\\t" }

local function is_array(v)
	if getmetatable(v) and getmetatable(v).__array then return true end
	local n = 0
	for k in pairs(v) do
		if type(k) ~= "number" or k < 1 or k % 1 ~= 0 then return false end
		n = n + 1
	end
	return n > 0 and n == #v
end

function json.encode(v)
	local ty = type(v)
	if v == nil or v == json.null then return "null"
	elseif ty == "boolean" then return tostring(v)
	elseif ty == "number" then
		if v ~= v or v == math.huge or v == -math.huge then return "null" end
		return tostring(v)
	elseif ty == "string" then
		return '"' .. v:gsub('[%c"\\]', function(c) return esc[c] or string.format("\\u%04x", c:byte()) end) .. '"'
	elseif ty == "table" then
		local out = {}
		if is_array(v) then
			for i = 1, #v do out[i] = json.encode(v[i]) end
			return "[" .. table.concat(out, ",") .. "]"
		end
		for k, x in pairs(v) do out[#out + 1] = json.encode(tostring(k)) .. ":" .. json.encode(x) end
		return "{" .. table.concat(out, ",") .. "}"
	end
	error("json: cannot encode " .. ty)
end

json.null = setmetatable({}, { __tostring = function() return "null" end })

function json.decode(s)
	local i = 1
	local function ws() i = s:find("[^ \t\r\n]", i) or #s + 1 end
	local function err(m) error("json: " .. m .. " at " .. i, 0) end
	local val
	local function str()
		i = i + 1
		local buf = {}
		while true do
			local j = s:find('["\\]', i)
			if not j then err("unterminated string") end
			buf[#buf + 1] = s:sub(i, j - 1)
			if s:sub(j, j) == '"' then i = j + 1; break end
			local c = s:sub(j + 1, j + 1)
			if c == "u" then
				local cp = tonumber(s:sub(j + 2, j + 5), 16)
				i = j + 6
				if cp >= 0xD800 and cp <= 0xDBFF and s:sub(i, i + 1) == "\\u" then
					local lo = tonumber(s:sub(i + 2, i + 5), 16)
					cp = 0x10000 + ((cp - 0xD800) << 10) + (lo - 0xDC00)
					i = i + 6
				end
				buf[#buf + 1] = utf8.char(cp)
			else
				buf[#buf + 1] = ({ b = "\b", f = "\f", n = "\n", r = "\r", t = "\t" })[c] or c
				i = j + 2
			end
		end
		return table.concat(buf)
	end
	function val()
		ws()
		local c = s:sub(i, i)
		if c == "{" then
			local o = {}
			i = i + 1; ws()
			if s:sub(i, i) == "}" then i = i + 1; return o end
			while true do
				ws()
				if s:sub(i, i) ~= '"' then err("expected key") end
				local k = str(); ws()
				if s:sub(i, i) ~= ":" then err("expected ':'") end
				i = i + 1
				local v = val()
				if v ~= json.null then o[k] = v end
				ws()
				c = s:sub(i, i); i = i + 1
				if c == "}" then return o elseif c ~= "," then err("expected ',' or '}'") end
			end
		elseif c == "[" then
			local a = setmetatable({}, { __array = true })
			i = i + 1; ws()
			if s:sub(i, i) == "]" then i = i + 1; return a end
			while true do
				local v = val()
				a[#a + 1] = v
				ws()
				c = s:sub(i, i); i = i + 1
				if c == "]" then return a elseif c ~= "," then err("expected ',' or ']'") end
			end
		elseif c == '"' then return str()
		elseif s:sub(i, i + 3) == "true" then i = i + 4; return true
		elseif s:sub(i, i + 4) == "false" then i = i + 5; return false
		elseif s:sub(i, i + 3) == "null" then i = i + 4; return json.null
		else
			local num = s:match("^-?%d+%.?%d*[eE]?[-+]?%d*", i)
			if not num or num == "" then err("unexpected '" .. c .. "'") end
			i = i + #num
			return math.tointeger(tonumber(num)) or tonumber(num)
		end
	end
	local v = val()
	if v ~= json.null then return v end
end
return json
