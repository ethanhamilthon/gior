# Records docs/demo.gif: `vhs docs/demo.tape` from the repo root.
# Needs a provider and a model picked in the database it runs with (see --db below).
Output docs/demo.gif
Set Shell "bash"
Set FontSize 15
Set Width 1100
Set Height 640
Set Padding 16
Set TypingSpeed 45ms
Set Theme "Catppuccin Mocha"

Hide
Type "export PATH=$PWD/target/release:$PATH && cd /tmp/tuse-demo && clear"
Enter
Sleep 500ms
Show

Type "tuse --db /tmp/tuse-demo.db --config ./init.lua"
Enter
Sleep 1.5s
Type "/"
Sleep 1.2s
Type "mo"
Sleep 1s
Escape
Backspace 3
Type "Read @"
Sleep 1s
Type "calc"
Sleep 600ms
Enter
Type "and make div() fail on zero, with a test"
Sleep 500ms
Enter
Sleep 45s
Ctrl+C
Sleep 500ms
