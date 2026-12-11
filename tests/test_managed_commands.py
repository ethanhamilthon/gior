import asyncio
import os
import signal
import sys
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from giorlib.utils.processes import live_groups, run_command


class ManagedCommandTests(unittest.IsolatedAsyncioTestCase):
    async def test_leader_exit_timeout_and_cancel_clean_same_group(self):
        for mode in ("exit", "timeout", "cancel"):
            with self.subTest(mode=mode), TemporaryDirectory() as tmp:
                ready = Path(tmp) / "group"
                fixture = (
                    "import os, pathlib, subprocess, sys, time; "
                    "subprocess.Popen([sys.executable, '-c', 'import time;time.sleep(15)']); "
                    "pathlib.Path(sys.argv[1]).write_text(str(os.getpgrp())); "
                    "time.sleep(15) if sys.argv[2] != 'exit' else None"
                )
                task = asyncio.create_task(run_command(sys.executable, "-c", fixture, str(ready), mode,
                                                        timeout=1 if mode == "timeout" else 5, stderr_limit=512))
                group = None
                try:
                    async with asyncio.timeout(4):
                        while not ready.exists() or not ready.read_text():
                            await asyncio.sleep(0.01)
                        group = int(ready.read_text())
                        if mode == "cancel":
                            task.cancel()
                            with self.assertRaises(asyncio.CancelledError):
                                await task
                        elif mode == "timeout":
                            with self.assertRaises(TimeoutError):
                                await task
                        else:
                            self.assertEqual((await task).returncode, 0)
                    self.assertFalse(live_groups({group}))
                    os.kill(os.getpid(), 0)
                finally:
                    if not task.done():
                        task.cancel()
                        await asyncio.gather(task, return_exceptions=True)
                    if group is not None and live_groups({group}):
                        os.killpg(group, signal.SIGKILL)

    async def test_launch_gate_does_not_execute_when_registration_fails(self):
        with TemporaryDirectory() as tmp:
            marker = Path(tmp) / "ran"
            def fail(_, witnesses):
                raise RuntimeError("registration failed")

            with self.assertRaisesRegex(RuntimeError, "registration failed"):
                await run_command(sys.executable, "-c", "from pathlib import Path; import sys; Path(sys.argv[1]).touch()",
                                  str(marker), timeout=1, report_group=fail)
            self.assertFalse(marker.exists())

    async def test_recycled_group_is_never_signalled_from_a_stale_record(self):
        from unittest.mock import patch

        from giorlib.utils import processes

        with patch.object(processes, "_live_members", return_value={321: {321: 456}}), \
                patch.object(processes, "process_identity", return_value=(321, 456)), \
                patch.object(processes, "signal_group") as send:
            with self.assertRaisesRegex(processes.CleanupIncomplete, "verify ownership"):
                await processes.close_groups({321: {321: 123}})
            send.assert_not_called()
