import asyncio
import os
import signal
import unittest

from giorlib.repl import Repl


class ReplLifecycleTests(unittest.IsolatedAsyncioTestCase):
    async def test_detached_stdout_cannot_block_interrupt_or_reuse(self):
        repl = Repl()
        ready = asyncio.Event()
        pid = None
        messages = []

        def output(text):
            nonlocal pid
            messages.append(text)
            for line in text.splitlines(keepends=True):
                if line.startswith("READY:") and line.endswith("\n"):
                    pid = int(line.removeprefix("READY:"))
                    ready.set()

        task = asyncio.create_task(repl.run("""
import signal, subprocess, sys, time
signal.signal(signal.SIGINT, signal.SIG_IGN)
child = subprocess.Popen([sys.executable, '-c', 'import time; time.sleep(15)'], start_new_session=True)
print('READY:' + str(child.pid) + '\\n.', flush=True)
time.sleep(15)
""", output))
        try:
            try:
                await asyncio.wait_for(ready.wait(), 4)
            except TimeoutError:
                self.fail(repr(messages))
            repl.interrupt()
            result = await asyncio.wait_for(task, 4)
            self.assertTrue(result.error)
            self.assertIsNone(repl.proc)
            os.kill(pid, 0)  # detached descendants are not contained by a process group
            again = await asyncio.wait_for(repl.run("print('usable')", lambda _: None), 4)
            self.assertIn("usable", again.output)
        finally:
            if pid is not None:
                try:
                    os.kill(pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
            try:
                await asyncio.wait_for(repl.stop(), 4)
            finally:
                task.cancel()
                await asyncio.gather(task, return_exceptions=True)


    async def test_background_shell_is_owned_even_after_leader_and_output_exit(self):
        from giorlib.utils.processes import live_groups

        repl = Repl()
        group = None
        try:
            result = await asyncio.wait_for(repl.run(
                "sh('sleep 15 </dev/null >/dev/null 2>&1 & echo $$', quiet=True)", lambda _: None), 4)
            self.assertFalse(result.error, result.output)
            group = int(result.output.strip())
            self.assertEqual(live_groups({group}), {group})
            await asyncio.wait_for(asyncio.gather(repl.stop(), repl.stop()), 4)
            self.assertFalse(live_groups({group}))
        finally:
            await repl.stop()
            if group is not None and live_groups({group}):
                os.killpg(group, signal.SIGKILL)
