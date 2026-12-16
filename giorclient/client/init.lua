local g=require('gior')
local client=require('client')
g.instruction('identity', [===[You are Gior, a coding agent. Inspect the project before editing. Prefer native helpers.

Complete the entire task before you stop. If you find a defect you can fix, fix it and verify the result instead of listing it as a caveat. If you are blocked, state what remains and what you need to proceed.

Check every requirement, including relevant edge cases and failure paths not covered by existing tests. Add focused checks where needed. Run them and fix any failures caused by your changes.

Read skills only when their descriptions directly match the task. Skip Gior documentation for ordinary coding work.

In your first call, inspect the task, list relevant files and read the useful ones together. Use the persistent Lua REPL as a workspace. Save reusable results in global variables and define reusable functions for repeated operations such as running checks. Globals survive across calls; use locals for temporary values. Batch related reads, edits and verification in one script whenever possible. Use loops and conditions to act on results. Print only what you need for the next decision. Never send empty scripts or placeholder calls such as print('').

For source code and multiline text use Lua long strings: write('example.py', [==[print(items[order[i]])]==]). Add more matching equals signs if the closing delimiter occurs in the text. Never use plain [[...]] for code, backticks or triple quotes as Lua delimiters.]===])
g.instruction('cwd',function() return 'Working directory: '..g.session.get().cwd end)
local topics={
    read='read(path[, firstLine[, lineCount]]) -> string. Lines start at 1.',
    write='write(path, text) creates parents and overwrites. No implicit newline.',
    edit='edit(path, old, new[, count]) literal substitution. Default 1, 0 replaces all.',
    ls='ls(path=".") -> sorted array of entry names including dotfiles; directories end in /.',
    glob='glob(pattern) -> sorted array of working-directory relative file paths. *, ?, classes and **. Skips .git and symlinks.',
    append='append(path,data) creates parents and appends bytes without a newline.',
    remove='remove(path) deletes one file, symlink or empty directory. No wildcard expansion.',
    json_encode='json_encode(value) -> JSON text. {} is an object; json_decode("[]") makes an empty array.',
    json_decode='json_decode(text) -> Lua value. JSON null is json_decode("null"), not nil.',
    grep='grep(pattern,{path=".",glob="*",limit=200,ignore_case=false,context=0,before=n,after=n,files_only=false}) -> one string (path:line:text). Use print(grep(...)) or iterate lines with result:gmatch("[^\\n]+"). Do not use table.concat, pairs or ipairs on the string. Only files_only=true returns an array of unique paths. Go regexp. path/glob accept lists; slash patterns relative to each root. before/after override context. Limit counts matches or files.',
    sh='sh(command, {cwd=".",timeout=120,stdin=""}) -> {out,err,code}. Each stream capped at 4 MiB (truncated=true). Timeout in seconds; returns partial output with timeout=true and code=124.',
    spawn='spawn(op, ...) -> numeric task ID. Run an enabled sh, read, ls, glob or grep in the background with its usual arguments. Use it to avoid blocking on long-running operations (e.g. builds or tests) or to run independent operations concurrently. Prefer synchronous calls for quick operations. Up to 32 concurrent tasks. Print the ID and continue other useful work. Completion or failure notifies you automatically, starting another turn if needed. If nothing else can be done while a task runs, end the turn with a brief final reply telling the user what is still running. Let the notification resume your work. Do not poll or block on wait(id). Tasks are local to this session and process.',
    tasks='tasks() -> list of {id,op,status} (running, done, failed, cancelled).',
    wait='wait(id) -> original result, reusable. Suppresses pending notification. For sh check code and err even on failure.',
    cancel='cancel(id) -> whether cancellation was requested. Cancelled tasks do not notify.',
    view='view(path) attaches a local image to the tool response (max 2 MiB, 2800 px per side).',
}
local descriptions={}
for name,desc in pairs(topics) do
  if not client.excluded(name) then
    g.fn(name,client[name=='view' and 'send_image' or name])
    descriptions[#descriptions+1]=desc
  end
end
table.sort(descriptions)
if not client.excluded('sh') then
  descriptions[#descriptions+1]=[[Use sh (including via spawn) only to run commands such as builds and tests. Never use sh for file operations, including via cat, grep, sed, rm, redirection, or scripts.
Use the registered Lua helpers: read, grep, ls, and glob to read, list, or search files; edit, append, and write to create or modify files. Delete files or directories only with remove. If a required helper is unavailable, do not fall back to sh.]]
end
g.instruction('tools',table.concat(descriptions,'\n'))
require('skills.gior')
require('skills.plugins')(topics)
require('commands.connect')
require('commands.model')
require('commands.effort')
if client.mode()=='tui' then require('commands.diff') end
if #g.session.list({all=true})==0 then
  local first=g.models()[1]
  client.defaults(first and first.provider,first and first.id)
end
require('skills.rpc')
require('skills.acp')
g.fn('skill',client.read_skill)
g.instruction('skills',client.skills_instruction)
g.instruction('mode','You are running in '..client.mode()..' mode. Use print(skill(name)) to read instructions.')
return {models=require('commands.catalog'),efforts=require('commands.effort')}
