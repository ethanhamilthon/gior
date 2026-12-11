"""Install plugins into Gior's user-owned package directory, not the app environment."""
from __future__ import annotations

import argparse
import hashlib
import asyncio
import math
import importlib.util
import re
import shutil
import sys
from importlib.metadata import PathDistribution
from pathlib import Path

from tomlkit.exceptions import TOMLKitError

from giorlib.plugins import GROUP
from giorlib.utils.processes import CleanupIncomplete, run_command
from giortui.plugin_config import enable_plugins
from giortui.shutdown import Shutdown


async def _install_command(command: list[str], timeout: float) -> int:
    shutdown = Shutdown()
    stopped = asyncio.Event()
    with shutdown.signals(stopped.set):
        task = asyncio.create_task(run_command(*command, timeout=timeout, terminal=True))
        signal_wait = asyncio.create_task(stopped.wait())
        try:
            await asyncio.wait((task, signal_wait), return_when=asyncio.FIRST_COMPLETED)
            if stopped.is_set():
                task.cancel()
                try:
                    await shutdown.finish(task)
                except asyncio.CancelledError:
                    pass
                return 1
            status = task.result().returncode
            return status if status >= 0 else 128 - status
        finally:
            signal_wait.cancel()


def install(argv: list[str], target: Path) -> int:
    parser = argparse.ArgumentParser(prog="gior install", description="Install Gior plugin packages")
    parser.add_argument("packages", nargs="+", metavar="PACKAGE", help="package name, Git URL or local path")
    parser.add_argument("--index-url", metavar="URL", help="use a different Python package registry")
    parser.add_argument("--no-enable", action="store_true", help="install without changing plugin settings")
    parser.add_argument("--timeout", type=float, default=900, metavar="SECONDS",
                        help="overall installation timeout (default: 900)")
    args = parser.parse_args(argv)
    if not math.isfinite(args.timeout) or args.timeout <= 0:
        parser.error("--timeout must be a finite positive number")
    packages = [_normalize(package) for package in args.packages]
    if uv := shutil.which("uv"):
        command = [uv, "pip", "install", "--python", sys.executable, "--target", str(target), "--upgrade"]
        if not args.no_enable:
            command.append("--reinstall")
        index_option = "--default-index"
    elif importlib.util.find_spec("pip") is not None:
        command = [sys.executable, "-m", "pip", "install", "--target", str(target), "--upgrade"]
        index_option = "--index-url"
    else:
        parser.error("the plugin installer requires uv on PATH or pip in Gior's Python environment")
    if args.index_url:
        command.extend((index_option, args.index_url))
    try:
        before = {} if args.no_enable else _plugin_metadata(target)
        status = asyncio.run(_install_command([*command, "--", *packages], args.timeout))
    except TimeoutError:
        parser.exit(1, "gior install: timed out\n")
    except CleanupIncomplete:
        parser.exit(1, "gior install: process cleanup incomplete\n")
    except OSError as exc:
        parser.exit(1, f"gior install: {exc}\n")
    if status or args.no_enable:
        return status

    config = target.parent / "plugins.toml"
    try:
        names = {
            entry.name
            for path, stamp in _plugin_metadata(target).items()
            if before.get(path) != stamp
            for entry in PathDistribution(path).entry_points
            if entry.group == GROUP and not entry.attr and not entry.extras
        }
        enable_plugins(config, names)
    except (OSError, ValueError, TOMLKitError) as exc:
        parser.exit(1, f"gior install: packages installed, but could not update {config}: {exc}\n")
    return 0


def _plugin_metadata(target: Path) -> dict[Path, tuple[int, int, int, int, int, bytes]]:
    # Identify installed/refreshed distributions, including same-version reinstalls.
    # The directory stamp also detects replacement when uv reuses cached file inodes.
    found = {}
    for path in target.glob("*.dist-info/entry_points.txt"):
        directory, metadata = path.parent.stat(), path.stat()
        found[path.parent] = (directory.st_ino, directory.st_ctime_ns,
                              metadata.st_ino, metadata.st_mtime_ns, metadata.st_size,
                              hashlib.sha256(path.read_bytes()).digest())
    return found


def _normalize(package: str) -> str:
    # A bare GitHub repository URL otherwise looks like a wheel/archive URL to pip.
    if re.fullmatch(r"https://github\.com/[\w.-]+/[\w.-]+/?", package):
        return "git+" + package.rstrip("/")
    path = Path(package).expanduser()
    if "://" not in package and path.exists():
        return str(path.resolve())
    return package
