"""Persistent Python REPL process. Protocol: one JSON line {"code": ...} on stdin,
merged stdout/stderr streamed back, then a line
`MARKER {"images": [...], "calls": {name: n}, "error": bool, "exit": int | None,
"edit_files": [...]}` (MARKER = argv[1]).
Each host function call is also reported live as a JSON line `{"call": name, "arg": str}`
on the event pipe (fd = argv[2]).

Run as `python -m giorlib.repl.worker MARKER EVENT_FD`."""
import ast, functools, json, os, socket, sys, traceback

from giorlib.repl import host
from giorlib.repl.bridge import PluginFunctionError, WorkerBridge
from giorlib.repl.host import ATTACHED, HOST, HostError, Shown

MARKER = sys.argv[1]
EVENT_FD = int(sys.argv[2]) if len(sys.argv) > 2 else None
if EVENT_FD is not None:
    os.set_inheritable(EVENT_FD, False)
proto = sys.stdin
sys.stdin = open(os.devnull)  # user code must not eat protocol input

CALLS: dict[str, int] = {}             # host function calls during the current run
EDIT_FILES: set[str] = set()
LINE_CHANGES: dict[str, tuple[int, int]] = {}


def report_shell_group(group: int, witnesses: dict[int, int]) -> None:
    if EVENT_FD is not None:
        # Keep one registration within the event pipe's atomic-write budget.
        witnesses = dict(list(witnesses.items())[:12])
        frame = json.dumps({"shell_group": group, "witnesses": witnesses}) + "\n"
        os.write(EVENT_FD, frame.encode())


host.report_shell_group = report_shell_group
LAST_EXIT: list[int | None] = [None]   # exit code of the last sh() in the current run


def tracked(f):
    name = f.__name__

    @functools.wraps(f)
    def wrapper(*args, **kwargs):
        CALLS[name] = CALLS.get(name, 0) + 1
        arg = args[0] if args else kwargs.get("path", next(iter(kwargs.values()), ""))
        if name == "edit" and arg:
            try:
                path = os.fspath(arg)
                if isinstance(path, str):
                    arg = os.path.realpath(os.path.expanduser(path))
                    EDIT_FILES.add(arg)
            except (OSError, TypeError, ValueError):
                pass  # let the underlying edit report invalid arguments
        if EVENT_FD is not None:
            try:
                os.write(EVENT_FD, (json.dumps({"call": name, "arg": str(arg)[:300]}) + "\n").encode())
            except OSError:
                pass
        r = f(*args, **kwargs)
        if name == "sh":
            LAST_EXIT[0] = r.code
        if name in ("edit", "write"):
            old, new = LINE_CHANGES.get(name, (0, 0))
            removed, added = r.line_changes
            LINE_CHANGES[name] = old + removed, new + added
        return r
    return wrapper


g = {"__name__": "__main__", "__builtins__": __builtins__,
     **{k: tracked(v) if callable(v) and not isinstance(v, type) else v for k, v in HOST.items()}}


bridge = None
if len(sys.argv) > 4:
    fd = int(sys.argv[3])
    os.set_inheritable(fd, False)
    bridge = WorkerBridge(socket.socket(fileno=fd))
    g.update({name: tracked(bridge.wrapper(name)) for name in json.loads(sys.argv[4])})
    g["PluginFunctionError"] = PluginFunctionError


def show(v: object, last: bool) -> None:
    """Print the repr of a top-level expression: always for the last one,
    and for host results (read/grep/edit/...) anywhere, so `read(a); read(b)` shows both."""
    if v is None or not (last or isinstance(v, Shown)):
        return
    if r := repr(v):  # empty repr = already printed
        print(r)


def run(code: str) -> bool:
    """Returns True if the code raised (the error is printed)."""
    try:
        body = ast.parse(code, "<repl>", "exec").body
        chunk: list[ast.stmt] = []

        def flush() -> None:
            if chunk:
                exec(compile(ast.Module(body=chunk[:], type_ignores=[]), "<repl>", "exec"), g)
                chunk.clear()

        for i, stmt in enumerate(body):
            if isinstance(stmt, ast.Expr):
                flush()
                v = eval(compile(ast.Expression(stmt.value), "<repl>", "eval"), g)
                show(v, i == len(body) - 1)
            else:
                chunk.append(stmt)
        flush()
    except SystemExit as e:
        print(f"SystemExit: {e.code}")
    except (HostError, PluginFunctionError) as e:
        print(f"{type(e).__name__}: {e}")
    except KeyboardInterrupt:
        print("KeyboardInterrupt")
    except BaseException as e:
        tb = e.__traceback__
        while tb and tb.tb_frame.f_code.co_filename == __file__:  # hide worker frames
            tb = tb.tb_next
        traceback.print_exception(type(e), e, tb)
    else:
        return False
    return True


while True:
    failed = False
    try:
        line = proto.readline()
        if not line:
            break
        CALLS.clear()
        EDIT_FILES.clear()
        LINE_CHANGES.clear()
        LAST_EXIT[0] = None
        failed = True  # stays True if interrupted before run() returns
        request = json.loads(line)
        if bridge is not None:
            bridge.run_id = request.get("run_id")
        failed = run(request["code"])
    except KeyboardInterrupt:
        pass
    if bridge is not None:
        bridge.run_id = None
    sys.stdout.flush()
    sys.stderr.flush()
    meta = {"images": ATTACHED, "calls": CALLS, "error": failed, "exit": LAST_EXIT[0],
            "edit_files": sorted(EDIT_FILES), "line_changes": LINE_CHANGES}
    if EVENT_FD is not None:
        try:
            os.write(EVENT_FD, b'{"done":true}\n')
        except OSError:
            pass
    sys.stdout.write("\n" + MARKER + " " + json.dumps(meta) + "\n")
    sys.stdout.flush()
    ATTACHED.clear()
