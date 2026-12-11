# Enable bundled plugins on install

`make install` enables every Gior entry point in the bundled plugin wheels
once those wheels have been installed successfully. Add missing `enabled`
settings to `$GIOR_HOME/plugins.toml` (default `~/.gior/plugins.toml`), but
preserve explicit settings, plugin options, and unrelated entries on reinstall.
Standalone `gior install` now shares this behavior; see
[Enable plugins on install](enable-plugins-on-install.md).

Verify a fresh install, a reinstall with an explicit opt-out, and that unrelated
settings survive. Discover IDs from the bundled wheels, not from packages already
installed in the user environment.

Verified with an isolated fresh install and reinstall: all three bundled plugins
were enabled on the fresh install, and the opt-out, plugin options, and third-party
settings survived reinstall. The workspace test suite also passed.
