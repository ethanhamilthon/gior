-- Tuse config (~/.tuse/init.lua): the standard starter.
-- Ask the agent about anything here: it reads its own docs with docs("config").
local t = require("tuse")
-- t.mode is the startup profile; --mode overrides the tui or headless default.

-- Providers come from API keys in the environment; add more here or with /providers.
-- Then pick a model with /models.
local function provider(name, env, base_url, protocol)
  local key = os.getenv(env)
  if key and key ~= "" then
    t.provider[name] = { base_url = base_url, api_key = key, protocol = protocol }
  end
end
provider("openai", "OPENAI_API_KEY", "https://api.openai.com/v1", "openai")
provider("anthropic", "ANTHROPIC_API_KEY", "https://api.anthropic.com/v1", "anthropic")
provider("openrouter", "OPENROUTER_API_KEY", "https://openrouter.ai/api/v1", "openai")

-- Project rules: AGENTS.md of the folder tuse starts in goes into the system prompt.
local f = io.open("AGENTS.md")
if f then
  t.system = t.system .. "\n\n# Project rules (AGENTS.md)\n\n" .. f:read("a")
  f:close()
end

-- Completes: type #name in a prompt to insert the text.
t.complete.short = "Keep the answer short: a few sentences at most."
t.complete.plan = "Do not change any files yet: make a plan first and wait for my go."

-- Slash commands: type / in the prompt. A returned string goes to the agent.
t.command.review = {
  desc = "Review the uncommitted changes",
  run = function()
    return "Review the uncommitted changes (git diff): bugs first, then anything unclear."
  end,
}
t.command.commit = {
  desc = "Commit the changes with a good message",
  run = function()
    return "Look at git status and git diff, then commit everything with a short, clear message."
  end,
}
