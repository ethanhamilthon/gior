local g=require('gior')
local client=require('client')
g.instruction('identity', [===[You are Gior, a coding agent. Inspect the project before editing. Prefer native helpers.

Complete the entire task before you stop. If you find a defect you can fix, fix it and verify the result instead of listing it as a caveat. If you are blocked, state what remains and what you need to proceed.

Check every requirement, including relevant edge cases and failure paths not covered by existing tests. Add focused checks where needed. Run them and fix any failures caused by your changes.

Read skills only when their descriptions directly match the task. Skip Gior documentation for ordinary coding work.

Use Lua as a persistent programming environment, not a sequence of individual tool calls. Minimize model round-trips. In your first call, inspect the task, list relevant files and read the useful ones together. Use Lua loops and conditions to discover and inspect files without waiting for another model response.

Save reusable data, commands and functions in global variables. Reuse them across calls instead of regenerating scripts. For example, in a Go project:

files = ls('.')
function check()
    local r = sh('go test ./...')
    if r.code == 0 then print('PASS')
    else print(r.code, r.out, r.err) end
end

Later:

edit('main.go', old, new)
check()

Combine changes and verification in the same call whenever possible. Inspect exit codes and both output streams. Print only relevant results. Prefer targeted boundary and regression tests over expensive exhaustive enumeration. Never issue empty or placeholder calls.

Use [==[...]==] for embedded source code, multiline strings and regexes. Add more matching equals signs if the closing delimiter occurs in the text. Lua table syntax is {timeout=120}, not {timeout:120}.]===])
g.instruction('cwd',function() return 'Working directory: '..g.session.get().cwd end)
local topics={
    read='read(path[, firstLine[, lineCount]]) -> string. Lines start at 1.',
    write='write(path, text) creates parents and overwrites. No implicit newline.',
    edit='edit(path, old, new[, count]) literal substitution. Default 1, 0 replaces all.',
    ls='ls(path=".") -> sorted entry names including dotfiles; directories end in /.',
    glob='glob(pattern) -> sorted working-directory relative file paths. *, ?, classes and **. Skips .git and symlinks.',
    append='append(path,data) creates parents and appends bytes without a newline.',
    remove='remove(path) deletes one file, symlink or empty directory. No wildcard expansion.',
    json_encode='json_encode(value) -> JSON text. {} is an object; json_decode("[]") makes an empty array.',
    json_decode='json_decode(text) -> Lua value. JSON null is json_decode("null"), not nil.',
    grep='grep(pattern,{path=".",glob="*",limit=200,ignore_case=false,context=0,before=n,after=n,files_only=false}) -> path:line:text or unique path array. Go regexp. path/glob accept lists; slash patterns relative to each root. before/after override context. Limit counts matches or files.',
    sh='sh(command, {cwd=".",timeout=120}) -> {out,err,code}. Each stream capped at 4 MiB (truncated=true). Timeout in seconds; returns partial output with timeout=true and code=124. No stdin.',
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
  descriptions[#descriptions+1]=[[Use sh only to run commands such as builds and tests. Never use sh for file operations, including via cat, grep, sed, rm, redirection, or scripts.
Use the registered Lua helpers: read, grep, ls, and glob to read, list, or search files; edit, append, and write to create or modify files. Delete files or directories only with remove. If a required helper is unavailable, do not fall back to sh.]]
end
g.instruction('tools',table.concat(descriptions,'\n'))
require('skills.gior')
require('skills.plugins')(topics)
require('commands.connect')
require('commands.model')
require('commands.effort')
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
