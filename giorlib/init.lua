-- Edit this file to customize plugin loading.
local gior = require("gior")
for _, name in ipairs(gior.plugins) do gior.load(name) end
