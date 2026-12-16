local g = require('gior')
return function(help)
    for _, c in ipairs(g.commands()) do
        help = help .. '/' .. c.name .. ': ' .. c.desc .. '\n'
    end
    require('client').skill{
        name='tui',
        desc='TUI reference: terminal controls, commands, mentions, steering and plugin UI.',
        body=[=[
# Interactive terminal (gior)
You are responding in the inline terminal UI, not an editor integration. The user controls the composer, command picker and session. Give copyable commands and real paths relative to the working directory. Do not claim to have clicked a menu or run a slash command from the agent REPL. Use print(skill('plugins')) before writing a package.

## Built-in commands
]=]..help..[=[

## Lifecycle and settings
Start `gior` in the target directory. A fresh session is a draft until first submission. /new inherits the current settings. /resume lists saved sessions for this directory; --resume ID selects one at startup. Replayed user and assistant messages are not proof that Lua globals survived a restart. A model needs an accessible provider; use /connect for provider name, protocol, base URL and key, /model to choose a provider/model, /effort for reasoning effort. Available effort labels are none, low, medium, high, xhigh and max; check model support. Never ask the user to paste a key into chat.

/diff lists net changes to text files (up to 4 MiB) made through write, edit, append and remove in this TUI session, including earlier turns after /resume. Snapshots are stored under the Gior home in diffs/. Shell and external edits are not tracked. Use ↑/↓ to select a file and Enter to pin its unified diff. Scroll with ↑/↓; Esc closes the panel.

## Input and activity
- Enter submits; Shift+Enter or Alt+Enter inserts a newline. Up/Down or Ctrl+P/Ctrl+N navigates history or choices depending on focus. Slash completion at the start or after whitespace can run a command at the cursor without sending the surrounding draft.
- During a turn Enter on ordinary input queues steering, not another independent session. Editing the pending draft withdraws it before acceptance. Watch for acceptance or rejection; do not promise that an already running tool will see it. Escape dismisses focused UI first, otherwise stops a busy turn. /stop cancels the turn and all running tasks in this session, even when idle. The status line shows running tasks separately from the number of spawns this turn. Tasks continue across session switches; completions wait for /resume before starting a follow-up turn. Ctrl+C can cancel a running command, clear input, stop a turn or exit depending on state. /quit exits; Ctrl+D on empty idle input also exits.
- Type @ at a word boundary to browse files and directories from the project root. Mentions are compact labels with payloads, not automatic file reads. Resolve the payload path using read, ls or view as appropriate. Ctrl+V can paste clipboard text or save an image under /var/tmp and insert a path mention. For a pasted image call view(path) if available; a path is not image bytes. Do not assume temporary paths remain valid on replay.
- The footer shows CTX used/limit only for manually configured limits. USD estimates use prices for each step; ≥ marks a subtotal when earlier usage was not priced.
- The UI shows streamed Markdown, tool activity and skill reads. It can summarize activity rather than show every byte. Report findings, edited paths and verification in the answer. Do not rely on a transient render or terminal-specific image protocol to convey essential information.

## Package integration
Native /new, /resume, /reload, /stop and /quit take priority. /connect, /model and /effort are Lua commands in __builtin. Register g.command(fn,{ns='notes',name='add',desc='Draft a note'}) for /notes:add. The live slash picker includes loaded user packages; the built-in list above is generated before those packages load. g.commands() enumerates package commands, not native UI actions. Commands run without arguments in session context; use require('client') for interaction, not terminal input or stdout.

client.pick(title,options) opens a picker and returns a one-based index. client.ask(markdown) takes text; distinguish empty input from nil cancellation. client.pin(type,text) replaces the panel between the draft and footer with Markdown ("md") or a unified diff ("diff"). Up to six wrapped rows are visible. ↑/↓ scroll overflowing content; Esc dismisses it before stopping a turn. client.notify(text) displays a muted `-- text` line. client.render(markdown) displays transient Markdown. client.append_input(text,{highlight=true,name='note'}) inserts an editable draft chunk displayed as an atomic @note. The user must submit it. The full content reaches the model, so never use a label to hide sensitive data. Keep dialogs short; do not block init or hooks waiting for input.

TUI asks before loading project packages and remembers the decision by canonical project path. Check trust and --no-plugins if a command is missing. Use /reload when idle for changes on disk; embedded changes need a rebuild and restart. See giorclient/tui/{tui,composer,picker,interaction,mentions,clipboard,render}.go.
]=],
    }
end
