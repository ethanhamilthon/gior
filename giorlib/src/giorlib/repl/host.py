"""Host functions injected into the REPL namespace: sh, read, grep, write, append, edit, remove, view.

Design rules (the model is the user):
- results are str subclasses, so they compose with normal Python (`out = sh("ls")`, `read(p).splitlines()`);
- their repr is human-readable (no quotes / escaped newlines) because the REPL prints the repr
  of the last expression; an empty repr means "already printed" and the worker skips it;
- results subclass Shown: the worker prints them even when they are not the last expression,
  so `read(a); read(b)` shows both files;
- failures raise HostError, which the worker prints as one line instead of a traceback.
"""
from __future__ import annotations

import asyncio, codecs, difflib, os, select, shutil, signal, subprocess, sys
from time import monotonic
from pathlib import Path

from giorlib.utils.images import load_image
from giorlib.utils.process_identity import pending_exit
from giorlib.utils.processes import close_groups, group_witnesses, launch_gate, release_gate, run_command

READ_LIMIT = 2000       # default max lines returned by read()
READ_MAX_CHARS = 8_000  # read()'s display stops at a line boundary past this (tool output is clipped at 10K)
GREP_LIMIT = 200        # default max output lines of grep()


class HostError(Exception):
    pass


class Shown(str):
    """Host result: the worker prints its repr wherever it appears as a top-level expression."""


class Msg(Shown):
    """Status message: repr without quotes."""

    def __repr__(self) -> str:
        return str(self)


class ShResult(Shown):
    """Command output (stdout+stderr). Extra attrs: .code, .ok"""

    code: int
    streamed: bool

    @property
    def ok(self) -> bool:
        return self.code == 0

    def __repr__(self) -> str:
        if self.streamed:  # output was already printed live
            return "" if self.ok else f"[exit {self.code}]"
        return str(self) + ("" if self.ok else f"\n[exit {self.code}]")


class FileText(Shown):
    """File content. repr = numbered lines (window given to read())."""

    path: str
    start: int
    end: int
    total: int

    def __repr__(self) -> str:
        lines, size = [], 0
        for l in str(self).splitlines():  # display stops at READ_MAX_CHARS so it is never clipped mid-file
            if lines and size + len(l) > READ_MAX_CHARS:
                break
            lines.append(l)
            size += len(l) + 1
        end = self.start + len(lines) - 1 if lines else self.end
        w = len(str(end))
        body = "\n".join(f"{self.start + i:>{w}}│{l}" for i, l in enumerate(lines))
        head = f"── {self.path} (lines {self.start}-{end} of {self.total})" \
            if (self.start > 1 or end < self.total) else f"── {self.path} ({self.total} lines)"
        if not body:
            return f"{head}\n(empty)"
        more = f"\n── {self.total - end} more lines: read({self.path!r}, start={end + 1})" \
            if end < self.total else ""
        return f"{head}\n{body}{more}"


def _p(path: str | os.PathLike) -> Path:
    return Path(path).expanduser()


def _read_text(p: Path) -> str:
    if not p.exists():
        raise HostError(f"{p}: no such file")
    if p.is_dir():
        raise HostError(f"{p}: is a directory")
    try:
        return p.read_text(encoding="utf-8")
    except UnicodeDecodeError:
        raise HostError(f"{p}: not a UTF-8 text file") from None


def _nlines(s: str) -> int:
    return s.count("\n") + (1 if s and not s.endswith("\n") else 0)


# Worker-only hook. A separate pipe lets the parent clean up sh() groups even
# if user code catches KeyboardInterrupt and never returns.
report_shell_group = None


# ---------------------------------------------------------------- sh
def sh(cmd: str, timeout: float | None = 120, cwd: str | None = None, quiet: bool = False) -> ShResult:
    """Run a shell command, streaming output without waiting for inherited EOF."""
    chunks = []
    decoder = codecs.getincrementaldecoder("utf-8")("replace")
    note = ""
    proc = None
    try:
        mask = signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGINT}) if report_shell_group else None
        try:
            argv = ("/bin/sh", "-c", cmd)
            gated = report_shell_group is not None
            proc = subprocess.Popen(
                launch_gate(argv) if gated else argv, cwd=cwd and str(_p(cwd)),
                stdin=subprocess.PIPE if gated else subprocess.DEVNULL,
                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True,
            )
            if gated:
                release_gate(proc, report_shell_group)
        finally:
            if mask is not None:
                signal.pthread_sigmask(signal.SIG_SETMASK, mask)
        assert proc.stdout is not None
        fd = proc.stdout.fileno()
        os.set_blocking(fd, False)
        deadline = monotonic() + timeout if timeout is not None else None

        def show(text):
            chunks.append(text)
            if not quiet and text:
                sys.stdout.write(text)
                sys.stdout.flush()

        def drain():
            for _ in range(16):
                try:
                    data = os.read(fd, 65536)
                except BlockingIOError:
                    return True
                if not data:
                    return False
                show(decoder.decode(data))
            return True

        output_open = True
        while not pending_exit(proc.pid):
            wait = min(0.025, max(0, deadline - monotonic())) if deadline is not None else 0.025
            if deadline is not None and not wait:
                asyncio.run(close_groups({proc.pid: {}}, anchored=True))
                note = f"[timeout after {timeout}s — killed]\n"
                break
            if select.select([fd] if output_open else [], [], [], wait)[0]:
                output_open = drain()
        if output_open:
            drain()
        show(decoder.decode(b"", final=True))
        show(note)
    except BaseException:
        if proc is not None:
            asyncio.run(close_groups({proc.pid: {}}, anchored=True))
        raise
    finally:
        if proc is not None:
            proc.stdout.close()
            try:
                if report_shell_group is not None:
                    witnesses = group_witnesses(proc.pid)
                    report_shell_group(proc.pid if witnesses is not None else -proc.pid, witnesses or {})
            finally:
                proc.wait(timeout=0.25)
    r = ShResult("".join(chunks))
    r.code, r.streamed = proc.returncode, not quiet
    return r


# ---------------------------------------------------------------- files
def read(path: str, start: int = 1, limit: int = READ_LIMIT) -> FileText:
    """Read a text file. Shown with line numbers; slice with start (1-based) and limit."""
    p = _p(path)
    lines = _read_text(p).splitlines(keepends=True)
    start = max(1, start)
    chunk = lines[start - 1 : start - 1 + limit]
    r = FileText("".join(chunk))
    r.path, r.start, r.end, r.total = str(path), start, start - 1 + len(chunk), len(lines)
    return r


def _line_changes(before: str, after: str) -> tuple[int, int]:
    matcher = difflib.SequenceMatcher(None, before.splitlines(), after.splitlines())
    removed = added = 0
    for tag, a, b, c, d in matcher.get_opcodes():
        if tag != "equal":
            removed += b - a
            added += d - c
    return removed, added


def write(path: str, content: str) -> Msg:
    """Create or overwrite a file (parent dirs are created)."""
    p = _p(path)
    if p.is_dir():
        raise HostError(f"{p}: is a directory")
    existed = p.exists()
    before = p.read_text(encoding="utf-8", errors="replace") if existed else ""
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(content, encoding="utf-8")
    result = Msg(f"{'overwrote' if existed else 'created'} {path} ({_nlines(content)} lines)")
    result.line_changes = _line_changes(before, content)
    return result


def append(path: str, content: str) -> Msg:
    """Append to a file (created if missing). Adds a newline before content if the file lacks one."""
    p = _p(path)
    if p.is_dir():
        raise HostError(f"{p}: is a directory")
    p.parent.mkdir(parents=True, exist_ok=True)
    prefix = ""
    if p.exists() and p.stat().st_size:
        with p.open("rb") as f:
            f.seek(-1, 2)
            if f.read(1) != b"\n":
                prefix = "\n"
    with p.open("a", encoding="utf-8") as f:
        f.write(prefix + content)
    return Msg(f"appended {_nlines(content)} lines to {path}")


def edit(path: str, old: str, new: str, count: int = 1) -> Msg:
    """Replace exact text `old` with `new`. `old` must occur exactly `count` times
    (count=0: replace all occurrences, at least one). Returns a diff of the change."""
    p = _p(path)
    text = _read_text(p)
    if not old:
        raise HostError("edit: `old` must be non-empty (use write/append to add text)")
    n = text.count(old)
    if n == 0:
        hint = ""
        stripped = old.strip()
        if stripped and stripped in text:
            hint = " (found after stripping whitespace — check indentation/newlines)"
        raise HostError(f"edit: `old` not found in {path}{hint}")
    if count and n != count:
        raise HostError(f"edit: `old` occurs {n} times in {path}, expected {count} — "
                        f"add surrounding context or pass count={n} / count=0")
    updated = text.replace(old, new)
    p.write_text(updated, encoding="utf-8")
    diff = difflib.unified_diff(text.splitlines(), updated.splitlines(),
                                f"a/{path}", f"b/{path}", n=2, lineterm="")
    body = "\n".join(list(diff)[2:])  # drop ---/+++ header
    if len(body) > 4000:
        body = body[:4000] + "\n… (diff truncated)"
    result = Msg(f"edited {path} ({n} replacement{'s' if n > 1 else ''})\n{body}")
    result.line_changes = _line_changes(text, updated)
    return result


def remove(path: str, recursive: bool = False) -> Msg:
    """Delete a file; directories require recursive=True."""
    p = _p(path)
    if not p.exists() and not p.is_symlink():
        raise HostError(f"{p}: no such file or directory")
    if p.is_dir() and not p.is_symlink():
        if not recursive:
            raise HostError(f"{p}: is a directory — pass recursive=True")
        shutil.rmtree(p)
        return Msg(f"removed directory {path}")
    p.unlink()
    return Msg(f"removed {path}")


# ---------------------------------------------------------------- search
class GrepResult(Shown):
    """Matching lines as `path:line:text` (context lines as `path-line-text`)."""

    def __repr__(self) -> str:
        return str(self) or "(no matches)"


_SKIP_DIRS = {".git", ".hg", ".svn", ".venv", "venv", "node_modules", "__pycache__", ".mypy_cache",
              ".pytest_cache", ".ruff_cache", ".tox", "dist", "build"}
_MAX_COL = 300  # long (minified) lines are cut


def _grep_rg(rg: str, pattern: str, path: Path, glob: str | None, ignore_case: bool,
             context: int) -> list[str]:
    cmd = [rg, "--line-number", "--with-filename", "--no-heading", "--color=never",
           "--max-columns", str(_MAX_COL), "--max-columns-preview"]
    if ignore_case:
        cmd.append("--ignore-case")
    if context:
        cmd += ["--context", str(context)]
    if glob:
        cmd += ["--glob", glob]
    cmd += ["--regexp", pattern]
    if path != Path("."):  # searching cwd implicitly gives `src/x.py` instead of `./src/x.py`
        cmd += ["--", str(path)]
    try:
        proc = asyncio.run(run_command(*cmd, timeout=60, stdout_limit=8 * 1024 * 1024,
                                       stderr_limit=8192, report_group=report_shell_group))
    except TimeoutError as exc:
        raise HostError("grep: timed out after 60 seconds") from exc
    if proc.returncode > 1:
        error = proc.stderr.decode(errors="replace").strip()
        raise HostError(f"grep: {error or f'rg exit {proc.returncode}'}")
    return proc.stdout.decode(errors="replace").splitlines()


def _grep_py(pattern: str, path: Path, glob: str | None, ignore_case: bool, context: int) -> list[str]:
    import fnmatch, re
    try:
        rx = re.compile(pattern, re.IGNORECASE if ignore_case else 0)
    except re.error as e:
        raise HostError(f"grep: bad pattern: {e}") from None
    if path.is_file():
        files = [path]
    else:
        files = []
        for root, dirs, names in os.walk(path):
            dirs[:] = sorted(d for d in dirs if d not in _SKIP_DIRS)
            files += [Path(root) / n for n in sorted(names)
                      if not glob or fnmatch.fnmatch(n, glob) or fnmatch.fnmatch(str(Path(root) / n), glob)]
    out: list[str] = []
    for f in files:
        try:
            lines = f.read_text(encoding="utf-8").splitlines()
        except (OSError, UnicodeDecodeError):
            continue
        hits = [i for i, l in enumerate(lines) if rx.search(l)]
        hit = set(hits)
        shown = -1
        for i in hits:
            lo, hi = max(i - context, shown + 1), min(i + context, len(lines) - 1)
            if context and out and shown >= 0 and lo > shown + 1:
                out.append("--")
            for j in range(lo, hi + 1):
                sep = ":" if j in hit else "-"
                out.append(f"{f}{sep}{j + 1}{sep}{lines[j][:_MAX_COL]}")
            shown = hi
    return out


def grep(pattern: str, path: str = ".", glob: str | None = None, ignore_case: bool = False,
         context: int = 0, limit: int = GREP_LIMIT) -> GrepResult:
    """Regex search in files (ripgrep if installed; skips .git/.venv/node_modules, respects .gitignore).
    Returns `path:line:text` lines; `glob` filters file names (e.g. "*.py"); `context` adds lines around."""
    p = _p(path)
    if not p.exists():
        raise HostError(f"{p}: no such file or directory")
    rg = shutil.which("rg")
    lines = _grep_rg(rg, pattern, p, glob, ignore_case, context) if rg \
        else _grep_py(pattern, p, glob, ignore_case, context)
    if len(lines) > limit:
        lines = lines[:limit] + [f"── … {len(lines) - limit} more lines; narrow the pattern/path/glob or raise limit"]
    return GrepResult("\n".join(lines))


# ---------------------------------------------------------------- images
ATTACHED: list[dict] = []  # images attached during the current run; sent to the host by the worker


def view(path: str, compress: str = "auto") -> Msg:
    """Attach an image (png/jpeg/gif/webp) so the model sees it after this tool call."""
    try:
        image, size = load_image(_p(path).resolve(), compress)
    except (OSError, ValueError) as exc:
        raise HostError(str(exc)) from exc
    ATTACHED.append(image)
    return Msg(f"attached {path} ({image['mime']}, {size // 1024} KB) — you will see it after this call")


HOST = {f.__name__: f for f in (sh, read, grep, write, append, edit, remove, view)}
HOST["HostError"] = HostError

SIGNATURES = """\
sh(cmd, timeout=120, cwd=None, quiet=False) -> str   # shell; output streams live; .code/.ok; no stdin
read(path, start=1, limit=2000) -> str               # file with line numbers; long files are paged
grep(pattern, path=".", glob=None, ignore_case=False, context=0, limit=200) -> str  # regex search, path:line:text
write(path, content)                                 # create/overwrite (makes parent dirs)
append(path, content)                                # append (creates file)
edit(path, old, new, count=1)                        # exact replace; `old` must match `count` times (0 = all); prints diff
remove(path, recursive=False)                        # delete file (dirs need recursive=True)
view(path, compress="auto")                          # attach a PNG/JPEG/GIF/WebP; optional "x2" or "x4" scaling"""
