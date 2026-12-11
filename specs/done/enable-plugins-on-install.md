# Enable plugins on install

`gior install` enables the Gior v1/v2 entry points installed or refreshed by
that command, without importing plugins or enabling unrelated packages already
on disk. Preserve explicit enablement and existing plugin options. Provide
`--no-enable` to skip config changes. Do not change config on installation
failure. `make install` uses the same path for bundled plugins.

Verified with the workspace test suite and an isolated installation: bundled
plugins were enabled, `--no-enable` left config unchanged, and reinstalling the
same version enabled its entry points without touching unrelated settings.
