import asyncio
import errno
import json
import os
import pty
import select
import signal
import subprocess
import sys
import termios
import time
import unittest
from tempfile import TemporaryDirectory


class CLIShutdownTests(unittest.IsolatedAsyncioTestCase):
    async def test_rpc_cleanup_failure_returns_error_and_nonzero_exit(self):
        code = """
from giorlib import Giorlib
from giorlib.utils.processes import CleanupIncomplete
from giortui.rpc import main
original = Giorlib.__aexit__
async def fail(self, *args):
    await original(self, *args)
    raise CleanupIncomplete('fixture')
Giorlib.__aexit__ = fail
raise SystemExit(main(['--db-path', ':memory:', '--no-plugins']))
"""
        proc = await asyncio.create_subprocess_exec(sys.executable, "-c", code,
                    stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE)
        request = b'{"jsonrpc":"2.0","id":1,"method":"rpc.shutdown"}\n'
        try:
            out, err = await asyncio.wait_for(proc.communicate(request), 6)
            self.assertEqual(json.loads(out)["error"]["data"]["kind"], "shutdown_incomplete")
            self.assertIn(b"shutdown incomplete", err)
            self.assertEqual(proc.returncode, 1)
        finally:
            if proc.returncode is None:
                proc.kill()
                await proc.wait()

    def test_tui_quit_and_hup(self):
        for mode in ("quit", "hup"):
            with self.subTest(mode=mode), TemporaryDirectory() as home:
                master, slave = pty.openpty()
                proc = None
                try:
                    env = {**os.environ, "GIOR_HOME": home, "GIOR_DB": ":memory:", "TERM": "xterm-256color"}
                    proc = subprocess.Popen([sys.executable, "-m", "giortui"], env=env, stdin=slave,
                                            stdout=slave, stderr=slave, start_new_session=True)
                    os.close(slave)
                    slave = None
                    data = b""
                    until = time.monotonic() + 8
                    while b"/connect" not in data and time.monotonic() < until:
                        if select.select([master], [], [], 0.1)[0]:
                            data += os.read(master, 8192)
                    self.assertIn(b"/connect", data)
                    if mode == "quit":
                        os.write(master, b"/quit\r")
                    else:
                        proc.send_signal(signal.SIGHUP)
                    until = time.monotonic() + 6
                    while proc.poll() is None and time.monotonic() < until:
                        if select.select([master], [], [], 0.1)[0]:
                            try:
                                data += os.read(master, 8192)
                            except OSError as exc:
                                if exc.errno != errno.EIO:
                                    raise
                                break
                    self.assertEqual(proc.wait(timeout=0.5), 0, repr(data[-1000:]))
                except OSError as exc:
                    if exc.errno == errno.EIO and proc is not None:
                        self.fail(f"TUI closed the PTY unexpectedly (status: {proc.poll()})")
                    raise
                finally:
                    if proc is not None and proc.poll() is None:
                        proc.kill()
                        proc.wait(timeout=2)
                    os.close(master)
                    if slave is not None:
                        os.close(slave)

    def test_busy_tui_and_installer_terminal_interrupt(self):
        from pathlib import Path

        from giorlib.utils.processes import live_groups

        tui = """
import json, sys
from pathlib import Path
from giorlib import Provider
from giorlib.core.agent import Agent
from giorlib.store import Store
from giortui.cli import main
root = Path(sys.argv[1])
store = Store(root / 'gior.db')
store.save_provider(Provider('fixture'))
store.create_session('fixture', 'stub', cwd=str(root))
store.close()
class Backend:
    model = 'stub'
    effort = None
    async def measure_step(self, *args):
        command = 'echo $$ > group; sleep 20'
        return {'role': 'assistant', 'tool_calls': [{'id': 'call', 'name': 'python',
                'arguments': json.dumps({'code': f'sh({command!r})'})}]}
async def backend(self, *args):
    return Backend()
Agent._get_backend = backend
sys.argv = ['gior']
main()
"""
        installer = """
import sys
from giortui.install import _install_command
import asyncio
raise SystemExit(asyncio.run(_install_command([sys.executable, '-c', sys.argv[1], sys.argv[2]], 10)))
"""
        builder = """
import os, pathlib, signal, subprocess, sys, time
signal.signal(signal.SIGINT, signal.SIG_DFL)
subprocess.Popen([sys.executable, '-c', 'import signal,time;signal.signal(signal.SIGINT,signal.SIG_IGN);time.sleep(20)'])
pathlib.Path(sys.argv[1]).write_text(str(os.getpgrp()))
print('BUILDER READY', flush=True)
time.sleep(20)
"""
        for mode in ("busy-quit", "busy-signal", "install"):
            with self.subTest(mode=mode), TemporaryDirectory() as home:
                ready = Path(home) / "group"
                env = {**os.environ, "GIOR_HOME": home, "GIOR_DB": str(Path(home) / "gior.db"),
                       "TERM": "xterm-256color"}
                env.pop("GIOR_METRICS", None)
                argv = ([sys.executable, "-c", installer, builder, str(ready)] if mode == "install"
                        else [sys.executable, "-c", tui, home])
                pid, master = pty.fork()
                if pid == 0:
                    os.chdir(home)
                    os.execve(sys.executable, argv, env)
                termios.tcsetwinsize(master, (24, 80))
                status = None
                group = None
                data = b""

                def pump():
                    if select.select([master], [], [], 0.03)[0]:
                        try:
                            return os.read(master, 8192)
                        except OSError as exc:
                            if exc.errno == errno.EIO:
                                return b""
                            raise
                    return b""

                try:
                    until = time.monotonic() + 8
                    if mode != "install":
                        while b"stub" not in data and time.monotonic() < until:
                            data += pump()
                        self.assertIn(b"stub", data, repr(data[-1500:]))
                        os.write(master, b"run\r")
                    while time.monotonic() < until:
                        data += pump()
                        if ready.exists() and (value := ready.read_text().strip()):
                            group = int(value)
                            break
                    self.assertIsNotNone(group, repr(data[-1500:]))
                    self.assertIn(group, live_groups({group}))
                    if mode == "install":
                        os.write(master, b"\x03")
                    elif mode == "busy-quit":
                        os.write(master, b"/quit\r")
                    else:
                        os.kill(pid, signal.SIGTERM)
                        os.kill(pid, signal.SIGHUP)
                    until = time.monotonic() + 5
                    while time.monotonic() < until:
                        data += pump()
                        child, result = os.waitpid(pid, os.WNOHANG)
                        if child:
                            status = os.waitstatus_to_exitcode(result)
                            break
                    self.assertEqual(status, 130 if mode == "install" else 0, repr(data[-1500:]))
                    self.assertFalse(live_groups({group}))
                finally:
                    if status is None:
                        os.kill(pid, signal.SIGKILL)
                        os.waitpid(pid, 0)
                    if group is not None and live_groups({group}):
                        os.killpg(group, signal.SIGKILL)
                    os.close(master)
