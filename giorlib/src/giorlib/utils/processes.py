"""Orderly cleanup for subprocess groups owned by Gior (POSIX, no daemon)."""
from __future__ import annotations

import asyncio
import os
import signal
import subprocess
from dataclasses import dataclass

from giorlib.utils.process_identity import pending_exit, process_identity


class CleanupIncomplete(RuntimeError):
    pass


def signal_group(group: int, sig: int) -> None:
    if group <= 1 or group == os.getpgrp():
        raise CleanupIncomplete("Refusing to signal an unowned process group")
    try:
        os.killpg(group, sig)
    except ProcessLookupError:
        pass


def _live_members(groups: set[int]) -> dict[int, dict[int, int | None]]:
    candidates = set()
    for group in groups:
        try:
            os.killpg(group, 0)
        except ProcessLookupError:
            continue
        except PermissionError:
            pass  # macOS may return EPERM for a zombie-only group
        candidates.add(group)
    if not candidates:
        return {}
    # killpg(0) includes zombies; they cannot execute and are not ours to reap.
    try:
        listing = subprocess.check_output(["/bin/ps", "-ax", "-o", "pid=,pgid=,stat="],
                                          text=True, timeout=0.25)
        result = {}
        for pid, group, state in map(str.split, listing.splitlines()):
            pid, group = int(pid), int(group)
            if group in candidates and not state.startswith("Z"):
                identity = process_identity(pid)
                stamp = identity[1] if identity is not None and identity[0] == group else None
                result.setdefault(group, {})[pid] = stamp
        return result
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        raise CleanupIncomplete("Could not verify managed process groups") from exc


def live_groups(groups: set[int]) -> set[int]:
    return set(_live_members(groups))


def group_witnesses(group: int) -> dict[int, int] | None:
    members = _live_members({group}).get(group)
    if members is None:
        return None  # verified empty; {} instead means live but unidentifiable
    return {pid: stamp for pid, stamp in members.items() if stamp is not None}


def group_leader(group: int) -> dict[int, int]:
    identity = process_identity(group)
    return {group: identity[1]} if identity is not None and identity[0] == group else {}


async def close_groups(groups: dict[int, dict[int, int]], *, grace: float = 0.12,
                       timeout: float = 1.0, anchored: bool = False) -> None:
    """Signal only owned groups. An unreaped child pins its numeric group ID.

    Without that pin, require a previously observed member to still match.
    If ownership is ambiguous, leave the group alone and report unverified cleanup.
    """
    loop = asyncio.get_running_loop()
    deadline = loop.time() + timeout
    remaining = {group: dict(witnesses) for group, witnesses in groups.items()}
    unknown = False
    for sig, end in ((signal.SIGTERM, min(deadline, loop.time() + grace)), (signal.SIGKILL, deadline)):
        if not remaining:
            break
        members = _live_members(set(remaining))
        remaining = {group: remaining[group] for group in members}
        for group, witnesses in list(remaining.items()):
            if not anchored and not any(process_identity(pid) == (group, stamp)
                                        for pid, stamp in witnesses.items()):
                unknown = True
                remaining.pop(group)
                continue
            # Preserve verified witnesses for survivors if TERM kills the leader.
            witnesses.update({pid: stamp for pid, stamp in members[group].items() if stamp is not None})
            try:
                signal_group(group, sig)
            except (OSError, CleanupIncomplete):
                continue  # attempt every owned group before reporting failures
        while remaining and loop.time() < end:
            await asyncio.sleep(min(0.025, max(0, end - loop.time())))
            remaining = {group: remaining[group] for group in live_groups(set(remaining))}
    if unknown:
        raise CleanupIncomplete("Could not verify ownership of a managed process group")
    if remaining:
        raise CleanupIncomplete("Live processes remain in managed process groups")


def launch_gate(command):
    # No workload code runs until the REPL has published the group. If the
    # worker exits first, its side of stdin closes and the gate exits on EOF.
    return ("/bin/sh", "-c", 'IFS= read -r ready && exec "$@" </dev/null', "gior-launch", *command)


def release_gate(proc, report_group):
    try:
        report_group(proc.pid, group_leader(proc.pid))
        proc.stdin.write(b"ready\n")
        proc.stdin.flush()
    finally:
        proc.stdin.close()


@dataclass(frozen=True)
class CommandResult:
    returncode: int
    stdout: bytes
    stderr: bytes


async def run_command(*command: str, timeout: float, stdout_limit: int = 0,
                      stderr_limit: int = 0, terminal: bool = False, report_group=None) -> CommandResult:
    """Nonblocking bounded output; process exit is independent of pipe EOF."""
    # POSIX Popen is synchronous: once it returns, cleanup owns the group before
    # the first await, including when the caller is cancelled during launch.
    pipe = subprocess.PIPE
    discard = None if terminal else subprocess.DEVNULL
    argv = launch_gate(command) if report_group is not None else command
    proc = subprocess.Popen(argv, stdin=pipe if report_group is not None else discard,
                            stdout=pipe if stdout_limit else discard,
                            stderr=pipe if stderr_limit else discard,
                            start_new_session=not terminal, **({"process_group": 0} if terminal else {}))
    loop = asyncio.get_running_loop()
    endpoints = [(proc.stdout, bytearray(), stdout_limit), (proc.stderr, bytearray(), stderr_limit)]
    foreground = False
    original_group = os.getpgrp()

    def set_foreground(group):
        old = signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGTTOU})
        try:
            os.tcsetpgrp(0, group)
        finally:
            signal.pthread_sigmask(signal.SIG_SETMASK, old)

    def collect():
        for file, buf, limit in endpoints:
            if file is None:
                continue
            for _ in range(8):
                try:
                    data = os.read(file.fileno(), 65536)
                except BlockingIOError:
                    break
                if not data:
                    break
                buf.extend(data[:max(0, limit - len(buf))])

    try:
        if report_group is not None:
            release_gate(proc, report_group)
        if terminal and os.isatty(0) and os.tcgetpgrp(0) == original_group:
            set_foreground(proc.pid)
            foreground = True
            signal_group(proc.pid, signal.SIGCONT)
        for file, _, _ in endpoints:
            if file is not None:
                os.set_blocking(file.fileno(), False)
        async with asyncio.timeout(timeout):
            while not pending_exit(proc.pid):
                collect()
                await asyncio.sleep(0.02)
        collect()
    finally:
        for file, _, _ in endpoints:
            if file is not None:
                file.close()
        if foreground:
            set_foreground(original_group)
        clean = False
        try:
            await close_groups({proc.pid: {}}, anchored=True)
            clean = True
        finally:
            deadline = loop.time() + 0.25
            while proc.poll() is None and loop.time() < deadline:
                await asyncio.sleep(0.02)
            if proc.poll() is None:
                raise CleanupIncomplete("Could not reap managed command")
            if report_group is not None:
                # Only unregister after the anchored group was verified empty.
                if clean:
                    report_group(-proc.pid, {})
    return CommandResult(proc.returncode, bytes(endpoints[0][1]), bytes(endpoints[1][1]))
