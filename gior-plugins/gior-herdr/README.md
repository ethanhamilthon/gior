# gior-herdr

Shows Gior activity in the current Herdr pane via `herdr pane report-agent`.
Outside a Herdr pane (`HERDR_PANE_ID` is unset), the plugin does nothing.

The monorepo’s `make install` installs this plugin with `gior`. To install just the plugin from the monorepo root:

```sh
gior install ./gior-plugins/gior-herdr
```

`make install`, `make dev`, and `gior install` enable Herdr automatically. To
enable it manually, add this to `$GIOR_HOME/plugins.toml` (default:
`~/.gior/plugins.toml`):

```toml
[plugins.herdr]
enabled = true
```

Then start Gior inside a Herdr pane. The plugin sends the session ID, a fixed
status label, and the session title for display in Herdr's Agents panel. Custom
agent rows can use the `$title` token. Gior
initially derives the title from the first line of the first user message (up to
80 characters); you can set your own title with `/rename`. Apart from the title,
the plugin does not send prompts, responses, Python arguments, or tool output.

Herdr uses Gior's v2 plugin API. It reports idle on session activation and at
turn end, including failed, stopped, and textless turns. It reports working
while a turn runs and releases the pane when Gior exits.
