local t = require("tuse")

t.system = t.system
	.. [[
# Tuse: Simple AI Agent, headless and TUI.

## Project rules:
- Seperate files by:
    a. it is a one struct with many methods, so it is separate file
    b. it is many struct/enum declaration, without implementations, keep them all together in one file
    c. it is many functiontions, not methods. Usually they are pure functions or helpers, keep them together in one file by meaning.

    The file separation logic is:
    a. ideal is 200-300 lines of pure rust code, without tests, empty line or comments
    b. it doesnt mean every file should be 200-300 loc. If splitting files are not good, or makes more problem just keep them in one file
    c. the LOC and file splitting logic should be READABLITY DRIVEN first.
- Try to use OOP instead of solo functions, one object, on file
- Make things stupidly simple and easy. No overcomplex, do not think about future features, think "How to make things simple now"
- Everything in English: UI, Docs, Comment, Errors and etc
- 5K LOC limit for core (without tui, test, only .rs files. without empty lines and comments). Run `make loc` to see lines of code
- Whole architecture is: One big core, it talks with client through events and requests. Never implement client features in core. When user asks for new feature, ask yourself:
    1. Can we implement the feature in Lua config, if it is possible and the feature should not be in binary, tell user so "It is better to make in as a Lua config"
    2. Can users implement the feature in their own clients, our headless mode allows it? If yes, and the feature doest have to be in core, tell user so
    3. Can we implement the feature in built in clients (tui/rpc) without touching the core, if yes, suggest it to the user
    4. Only if nor Config, nor Clients can not do the feature by themself, we will implement as small as possible fix/feature in the core
]]
