"""Kernel process identities used to reject recycled PGIDs during cleanup."""
from __future__ import annotations

import ctypes as C
import errno
import os
import sys
from pathlib import Path


if sys.platform == "darwin":
    class _BSDInfo(C.Structure):
        _fields_ = [("ids", C.c_uint32 * 12), ("names", C.c_char * 48),
                    ("group_fields", C.c_uint32 * 6), ("seconds", C.c_uint64), ("micros", C.c_uint64)]

    class _SigInfo(C.Structure):
        _fields_ = [("signo", C.c_int), ("error", C.c_int), ("code", C.c_int),
                    ("pid", C.c_int), ("uid", C.c_uint), ("status", C.c_int),
                    ("rest", C.c_uint64 * 10)]

    _libc = C.CDLL(None, use_errno=True)
    _info = _libc.proc_pidinfo
    _info.argtypes = (C.c_int, C.c_int, C.c_uint64, C.c_void_p, C.c_int)
    _waitid = _libc.waitid
    _waitid.argtypes = (C.c_int, C.c_uint, C.POINTER(_SigInfo), C.c_int)


def process_identity(pid: int) -> tuple[int, int] | None:
    if sys.platform == "darwin":
        info = _BSDInfo()
        if _info(pid, 3, 0, C.byref(info), C.sizeof(info)) != C.sizeof(info):
            return None
        return info.group_fields[1], info.seconds * 1_000_000 + info.micros
    try:
        stat = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
        return int(stat[2]), int(stat[19])
    except (OSError, IndexError, ValueError):
        return None


def pending_exit(pid: int) -> bool:
    """Check for an exited child without reaping it or releasing its PID."""
    if hasattr(os, "waitid"):
        return os.waitid(os.P_PID, pid, os.WEXITED | os.WNOHANG | os.WNOWAIT) is not None
    info = _SigInfo()
    # Darwin idtype_t P_PID=1; WEXITED=4. Python exposes the other flags.
    if _waitid(1, pid, C.byref(info), 4 | os.WNOHANG | os.WNOWAIT):
        error = C.get_errno()
        if error == errno.EINTR:
            return False
        raise OSError(error, os.strerror(error))
    return bool(info.pid)
