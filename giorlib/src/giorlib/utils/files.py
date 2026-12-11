"""File helpers for callers that cannot accept pipes or other special files."""
import errno
import os
import stat


def regular_file_opener(path, flags):
    """Open without waiting for a FIFO peer, then verify the opened object."""
    fd = os.open(path, flags | getattr(os, "O_NONBLOCK", 0))
    try:
        if not stat.S_ISREG(os.fstat(fd).st_mode):
            raise OSError(errno.EINVAL, "not a regular file", path)
    except BaseException:
        os.close(fd)
        raise
    return fd
