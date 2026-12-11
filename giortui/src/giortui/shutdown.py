"""CLI-only signal handling and one deadline for orderly retirement."""
import asyncio
import signal
from contextlib import contextmanager

from giorlib.utils.processes import CleanupIncomplete


class Shutdown:
    def __init__(self):
        self.loop = asyncio.get_running_loop()
        self.deadline = None
        self.repeated = asyncio.Event()

    def begin(self):
        if self.deadline is None:
            self.deadline = self.loop.time() + 5
        return self.deadline

    def remaining(self):
        return max(0, self.begin() - self.loop.time())

    @contextmanager
    def signals(self, retire):
        installed = {}
        previous_mask = None

        def received():
            if self.deadline is not None:
                self.repeated.set()
            self.begin()
            retire()

        try:
            for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
                previous = signal.getsignal(sig)
                self.loop.add_signal_handler(sig, received)
                installed[sig] = previous
            previous_mask = signal.pthread_sigmask(signal.SIG_UNBLOCK, installed)
            yield
        finally:
            for sig, previous in installed.items():
                self.loop.remove_signal_handler(sig)
                signal.signal(sig, previous)
            if previous_mask is not None:
                signal.pthread_sigmask(signal.SIG_SETMASK, previous_mask)

    async def finish(self, awaitable):
        task = asyncio.ensure_future(awaitable)
        done, _ = await asyncio.wait((task,), timeout=self.remaining())
        if not done:
            task.cancel()
            raise CleanupIncomplete("Orderly shutdown exceeded its deadline")
        return task.result()
