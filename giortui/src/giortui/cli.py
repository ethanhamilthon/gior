"""Command-line entry point and inline TUI startup."""
from __future__ import annotations


def main(*, default_plugins: tuple[str, ...] = ()) -> None:
    import os
    import sys

    argv = sys.argv[1:]
    if argv[:1] == ["rpc"]:
        from giortui.rpc import main as rpc_main

        raise SystemExit(rpc_main(argv[1:], default_plugins=default_plugins))
    if argv[:1] == ["install"]:
        from giorlib import PLUGIN_PACKAGES
        from giortui.install import install

        raise SystemExit(install(argv[1:], PLUGIN_PACKAGES))
    if argv in (["-h"], ["--help"]):
        print("Usage: gior                 Start the inline TUI\n"
              "       gior install [--no-enable] [--timeout SECONDS] [--index-url URL] PACKAGE [PACKAGE ...]\n"
              "       gior rpc [OPTIONS]   Serve JSON-RPC over stdio\n"
              "       gior install --help   Show plugin installation help")
        return
    if argv:
        raise SystemExit(f"Unknown arguments: {argv!r}. See gior --help.")

    from giorlib import GIOR_HOME, PLUGIN_PACKAGES, Giorlib, configure_metrics
    from giortui.app import AgentApp

    if PLUGIN_PACKAGES.is_dir():
        # Keep Gior and its own dependencies ahead of packages installed as plugins.
        sys.path.append(str(PLUGIN_PACKAGES.resolve()))
    if path := os.environ.get("GIOR_METRICS"):
        configure_metrics(path)
    from giorlib.utils.processes import CleanupIncomplete

    try:
        AgentApp(Giorlib(plugins_file=GIOR_HOME / "plugins.toml", default_plugins=default_plugins)).run()
    except CleanupIncomplete:
        print("gior: shutdown incomplete", file=sys.stderr)
        raise SystemExit(1) from None
