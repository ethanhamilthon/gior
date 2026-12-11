"""Inline terminal app: renders Agent events and handles keys. Contains no agent logic.

Output model: finished blocks are printed once into the terminal scrollback (scroll/copy with
the terminal itself). Only the live region at the bottom is redrawn: blocks still streaming,
the input (or an inline prompt) and the status line."""
from __future__ import annotations

import asyncio, os, signal, time
from pathlib import Path

from giorlib import ActiveSession, Giorlib, PromptNotAccepted, SessionSnapshot
from giorlib.activity import summarize
from giorlib.utils.processes import CleanupIncomplete
from giortui.shutdown import Shutdown
from giortui.clipboard import is_clipboard_paste, read_clipboard
from giortui.commands import ALLOWED_WHILE_BUSY, COMMANDS, MENU, parse
from giortui.editor import Editor, is_enter
from giortui.filepick import FilePick
from giortui.markdown import markdown_lines
from giortui.prompts import Ask, Item, Menu, Pick, Prompt
from giortui.activity import CallLine, reasoning_line, spinner_line
from giortui.render import ACCENT, Renderable, Text
from giortui.screen import Screen

def token_count(value: int | None) -> str:
    if value is None:
        return "—"
    if value >= 999_500:
        return f"{value / 1_000_000:.1f}M"
    if value >= 1_000:
        return f"{(value + 500) // 1_000}K"
    return str(value)


FPS = 60
STATUS_PREFIX = "#4a4a4a"  # status bar: labels darker than the numbers
STATUS_VALUE = "#7a7a7a"


def _home_path(path: str) -> str:
    home = os.path.expanduser("~")
    return "~" + path[len(home):] if path == home or path.startswith(home + os.sep) else path


# ---------------------------------------------------------------- blocks
class Block:
    gap = True  # blank line before the block
    done = True  # finished blocks can move to the scrollback

    def __init__(self) -> None:
        self.version, self._cache = 0, (None, [])

    def changed(self) -> None:
        self.version += 1

    def renderable(self) -> Renderable:
        raise NotImplementedError

    def lines(self, scr: Screen) -> list[str]:
        key = (self.version, scr.width)
        if self._cache[0] != key:
            self._cache = (key, ([""] if self.gap else []) + scr.render(self.renderable()))
        return self._cache[1]


class Static(Block):
    def __init__(self, r: Renderable, gap: bool = True) -> None:
        super().__init__()
        self.r, self.gap = r, gap

    def renderable(self) -> Renderable:
        return self.r


class MarkdownBlock(Block):
    done = False

    def __init__(self) -> None:
        super().__init__()
        self.text = ""

    def renderable(self) -> Renderable:
        return lambda w: markdown_lines(self.text, w)


class StepBlock(Block):
    """Render one row for all the tool calls in a model step."""
    def __init__(self, gap: bool) -> None:
        super().__init__()
        self.gap = gap
        self.calls: list[CallLine] = []
        self.done = self.failed = False

    def lines(self, scr: Screen) -> list[str]:
        completed = [call.snapshot() for call in self.calls if call.done]
        active = next((call for call in self.calls if call.state == "running"), None)
        pending = next((call for call in self.calls if not call.done), None)
        template = active or pending or self.calls[-1]
        if completed:
            data = summarize(completed)
            data["failed"] |= self.failed
            line = CallLine.from_snapshot(data)
            if not self.done:
                line.state, line.action = template.state if pending else "running", template.action
                if active:
                    line.started = active.started - data["elapsed"]
                    line.ended = None
                    line.size += active.size
                    for name, count in active.calls.items():
                        line.calls[name] = line.calls.get(name, 0) + count
        else:
            line = template
        return ([""] if self.gap else []) + [line.render(scr.width)]


# ---------------------------------------------------------------- app
class AgentApp:
    def __init__(self, g: Giorlib) -> None:
        self.scr = Screen()
        self.g = g
        self.session: ActiveSession
        self.events_task: asyncio.Task | None = None
        self.status, self.flash = "ready", ""
        self.chat = Ask(multiline=True)  # the chat input is an Ask without a title
        self.input = self.chat.ed = Editor(file_refs=True)
        self.slash = Menu(MENU)  # "/" command menu above the chat input
        self.history: list[str] = []
        self.hist_i, self.draft = 0, ""
        self.steering: str | None = None
        self.steering_task: asyncio.Task | None = None
        self.prompt: Prompt | None = None
        self.live: list[Block] = []      # blocks still changing (redrawn every frame)
        self.pending: list[str] = []     # finished lines not yet printed
        self.md: MarkdownBlock | None = None
        # current turn: tool call lines, spinner state
        self.call_lines: dict[int, CallLine] = {}   # this step's calls by stream index
        self.queued: list[CallLine] = []            # calls of the step waiting to run
        self.running: CallLine | None = None
        self.step_block: StepBlock | None = None
        self.turn_started: float | None = None
        self.steps = 0
        self.reasoning_started: float | None = None
        self.reasoning_ended: float | None = None
        self.reasoning = ""                         # transient preview for this step
        self.gap_next = True                        # blank line before the next call line
        self.tasks: set[asyncio.Task] = set()
        self.command: asyncio.Task | None = None
        self.submission: asyncio.Task | None = None
        self.redraw = asyncio.Event()
        self.redraw.set()
        self._next_frame = 0.0
        self._frame_timer: asyncio.TimerHandle | None = None
        self.quit = asyncio.Event()
        self.shutdown: Shutdown | None = None

    def run(self) -> None:
        asyncio.run(self.main())

    # ---------------------------------------------------------------- output
    def invalidate(self, *, immediate: bool = False) -> None:
        loop = asyncio.get_running_loop()
        if immediate or loop.time() >= self._next_frame:
            if self._frame_timer is not None:
                self._frame_timer.cancel()
                self._frame_timer = None
            self.redraw.set()
        elif not self.redraw.is_set() and self._frame_timer is None:
            self._frame_timer = loop.call_at(self._next_frame, self._stream_frame)

    def _stream_frame(self) -> None:
        self._frame_timer = None
        self.redraw.set()

    def commit(self, force: bool = False) -> None:
        while self.live and (force or self.live[0].done):
            self.pending += self.live.pop(0).lines(self.scr)
        self.invalidate()

    def print(self, r: Renderable, gap: bool = True) -> None:
        self.live.append(Static(r, gap))
        self.commit()

    async def info(self, md: str) -> None:
        self.print(lambda w: markdown_lines(md, w, "dim"))

    async def error(self, text: str) -> None:
        self.print(Text(text, style="red"))

    def draw(self) -> None:
        scr = self.scr
        live: list[str] = []
        for b in self.live:
            live += b.lines(scr)
        if self.turn_started is not None:
            if not self.live and self.gap_next:
                live.append("")
            if self.reasoning:
                live.append(reasoning_line(scr.width, self.reasoning))
            live.append(spinner_line(scr.width, time.monotonic() - self.turn_started, self.steps,
                                     steering=self.steering is not None))
        live.append("")
        lines, (r, c) = (self.prompt or self.chat).render(scr)
        if self.prompt is None and self.slash_open():
            above = self.slash.lines(scr, "Commands")
            lines, r = above + lines, r + len(above)
        lines += scr.render(self.status_line(scr.width))
        cursor = (len(live) + r, c)
        committed, self.pending = self.pending, []
        scr.draw(committed, live + lines, cursor)

    def status_line(self, width: int = 80) -> Text:
        if self.flash:
            return Text(self.flash, style=ACCENT)
        s = self.session.info
        left = (s.model or "—") + (f"/{s.effort}" if s.effort else "")
        u = self.session.usage
        ratio = u.cache_ratio
        center = [("↑", token_count(u.input)),
                  ("↓", token_count(u.output)),
                  ("C", "—" if ratio is None else f"{ratio:.0%}"),
                  ("CTX", token_count(u.context))]
        center_w = sum(len(p) + len(v) for p, v in center) + len(center) - 1
        right = _home_path(self.session.info.cwd or self.g.cwd)
        # left | center (centered) | right; degrade to simple spacing when narrow
        start = max((width - center_w) // 2, len(left) + 2)
        gap = max(width - start - center_w - len(right), 2)
        if start + center_w + gap + len(right) > width:
            right = "…" + right[-max(width - start - center_w - 3, 0):] if width - start - center_w > 3 else ""
            gap = max(width - start - center_w - len(right), 2) if right else 0
        text = Text.assemble((left, STATUS_VALUE), " " * (start - len(left)))
        for k, (prefix, value) in enumerate(center):
            text.append(" " if k else "")
            text.append(prefix, STATUS_PREFIX)
            text.append(value, STATUS_VALUE)
        if right:
            text.append(" " * gap)
            text.append(right, STATUS_VALUE)
        return text

    # ---------------------------------------------------------------- prompts (used by commands)
    async def ask_prompt(self, p: Prompt):
        self.prompt = p
        self.invalidate()
        try:
            return await p.result
        finally:
            self.prompt = None
            self.invalidate()

    async def pick(self, title: str, items: list[Item], **kw) -> str | None:
        return await self.ask_prompt(Pick(title, items, **kw))

    async def ask(self, label: str, **kw) -> str | None:
        return await self.ask_prompt(Ask(label, **kw))

    def clear(self) -> None:
        self.print(Text(f"── new session #{self.session.info.id} ──", style="dim"))

    def activity_lines(self, data: dict) -> list[str]:
        if data["kind"] == "call":
            line = CallLine.from_snapshot(data["call"])
            return ([""] if data["gap"] else []) + [line.render(self.scr.width)]
        if data["kind"] == "summary":
            return ([""] if data["gap"] else []) + [
                spinner_line(self.scr.width, data["elapsed"], data["steps"], done=True)
            ]
        return []

    def show_resumed_session(self, snapshot: SessionSnapshot) -> None:
        self.print(Text(f"── resumed session #{self.session.info.id} ──", style="dim"))
        activity = iter(snapshot.activity)
        event = next(activity, None)
        for position, message in enumerate(snapshot.transcript, start=1):
            while event is not None and event[0] < position:
                _, data = event
                self.pending += self.activity_lines(data)
                event = next(activity, None)
            if content := message.get("content"):
                if message["role"] == "user":
                    self.pending += [""] + self.scr.render_user_message(content)
                elif message["role"] == "assistant":
                    self.pending += [""] + markdown_lines(content, self.scr.width)
        while event is not None:
            _, data = event
            self.pending += self.activity_lines(data)
            event = next(activity, None)

    def exit(self) -> None:
        if self.shutdown is not None:
            self.shutdown.begin()
        self.quit.set()
        self.redraw.set()

    # ---------------------------------------------------------------- main loop
    async def main(self) -> None:
        loop = asyncio.get_running_loop()
        self.shutdown = shutdown = Shutdown()
        self.g._skip_grace = shutdown.repeated
        with self.scr.input_mode(), shutdown.signals(self.exit):
            loop.add_signal_handler(signal.SIGWINCH, lambda: self.invalidate(immediate=True))
            try:
                await self.g.__aenter__()
                ui = asyncio.create_task(self.run_ui(loop))
                quitting = asyncio.create_task(self.quit.wait())
                try:
                    await asyncio.wait((ui, quitting), return_when=asyncio.FIRST_COMPLETED)
                    if not ui.done():
                        ui.cancel()
                    try:
                        await shutdown.finish(ui)
                    except asyncio.CancelledError:
                        if not self.quit.is_set():
                            raise
                finally:
                    quitting.cancel()
                    await shutdown.finish(self.g.__aexit__(None, None, None))
                    if self.events_task is not None:
                        await shutdown.finish(self.events_task)
            finally:
                loop.remove_signal_handler(signal.SIGWINCH)
                if self._frame_timer is not None:
                    self._frame_timer.cancel()
                if hasattr(self, "session"):
                    self.commit(force=True)
                    if shutdown.remaining():
                        self.scr.draw(self.pending, [], None)

    async def activate(self, sid: str, *, reason: str | None = None) -> None:
        previous = self.events_task
        active = await self.g.start(sid, reason=reason)
        if previous is not None and active is self.session:
            return
        self.session = active
        if previous is not None:
            await previous
        self.events_task = asyncio.create_task(self.consume_events(self.session))

    async def run_ui(self, loop) -> None:
        try:
            local = await self.g.session.list(cwd=self.g.cwd, limit=1)
            if local and not (await self.g.session.get(local[0].id)).transcript:
                sid = local[0].id
            else:
                last = local or await self.g.session.list(limit=1)
                sid = await self.g.session.new(inherit=last[0].id if last else None)
            await self.activate(sid)
            if err := self.session.check_ready():
                await self.info(err)
            self.spawn(self.read_keys())
            self.spawn(self.tick())
            while not self.quit.is_set():
                await self.redraw.wait()
                self.redraw.clear()
                if not self.quit.is_set():
                    self.draw()
                    self._next_frame = loop.time() + 1 / FPS
        finally:
            tasks = tuple(self.tasks)
            for task in tasks:
                task.cancel()
            if tasks:
                _, pending = await asyncio.wait(tasks, timeout=1.5)
                if pending:
                    raise CleanupIncomplete("TUI tasks did not retire")

    def spawn(self, coro) -> asyncio.Task:
        task = asyncio.create_task(coro)
        self.tasks.add(task)
        task.add_done_callback(self.tasks.discard)
        return task

    async def read_keys(self) -> None:
        while not self.quit.is_set():
            try:
                key = await self.scr.term.async_inkey(esc_delay=0.025)
            except (EOFError, OSError, RuntimeError):
                self.exit()
                return
            if not key:
                self.exit()
                return
            try:
                if self.prompt is None and is_clipboard_paste(key):
                    await self.paste()
                else:
                    self.on_key(key)
            except Exception as e:  # never let a key handler kill the app
                self.flash = f"{type(e).__name__}: {e}"
            self.invalidate(immediate=True)

    async def paste(self) -> None:
        self.flash = ""
        value = await read_clipboard()
        if isinstance(value, Path):
            left = self.input.text[:self.input.cur]
            right = self.input.text[self.input.cur:]
            prefix = " " if left and not left[-1].isspace() else ""
            suffix = " " if right and not right[0].isspace() else ""
            self.input.insert(f"{prefix}`{value}`{suffix}")
        elif value:
            self.input.insert(value)
        self.cancel_edited_steering()
        self.slash.filter(self.input.text)

    # ---------------------------------------------------------------- keys
    def on_key(self, key) -> None:
        k, name, w = str(key), key.name or "", self.scr.user_box_width
        self.flash = ""
        if name == "KEY_CTRL_C" or k == "\x03":  # Ctrl+C: cancel prompt → clear input → quit
            if self.prompt:
                self.prompt.cancel()
            elif self.input.text:
                self.input.set("")
                self.cancel_steering()
            else:
                self.exit()
            return
        if self.prompt:
            self.prompt.key(key, w)
            return
        if self.slash_open() and self.slash_key(key):
            self.cancel_edited_steering()
            self.slash.filter(self.input.text)
            return
        if k == "@" and not key.is_sequence and not self.input.text.lstrip().startswith("/"):
            pos = self.input.cur
            command_running = self.command is not None and not self.command.done()
            if not command_running and (pos == 0 or self.input.text[pos - 1].isspace()):
                picker = FilePick(self, Path(self.session.info.cwd or self.g.cwd))
                self.prompt = picker
                picker.navigate(picker.root, initial=True)
                self.spawn(self.insert_file(picker))
                return
        if name == "KEY_ESCAPE":
            if self.session.busy:
                self.cancel_steering()
                self.session.stop()
                self.on_status("stopping…")
        elif is_enter(key):
            self.submit()
        elif (name == "KEY_CTRL_D" or k == "\x04") and not self.input.text:  # Ctrl+D on empty input
            self.exit()
        elif name == "KEY_UP":
            if not self.input.move_row(-1, w) and self.hist_i > 0:
                if self.hist_i == len(self.history):
                    self.draft = self.input.text
                self.hist_i -= 1
                self.input.set(self.history[self.hist_i])
        elif name == "KEY_DOWN":
            if not self.input.move_row(1, w) and self.hist_i < len(self.history):
                self.hist_i += 1
                self.input.set(self.history[self.hist_i] if self.hist_i < len(self.history)
                               else self.draft)
        else:
            self.input.handle(key, w)
        self.cancel_edited_steering()
        self.slash.filter(self.input.text)

    async def insert_file(self, picker: FilePick) -> None:
        if value := await self.ask_prompt(picker):
            self.input.text = self.input.text[:self.input.cur] + value + self.input.text[self.input.cur:]
            self.input.cur += len(value)
            self.cancel_edited_steering()
            self.slash.filter(self.input.text)
            self.invalidate()

    def cancel_edited_steering(self) -> None:
        if self.steering is not None and self.steering != self.input.text.strip():
            self.cancel_steering()

    def cancel_steering(self) -> None:
        self.steering = None
        if self.steering_task is not None:
            self.steering_task.cancel()
            self.steering_task = None

    def turn_active(self) -> bool:
        return self.session.busy or (self.submission is not None and not self.submission.done())

    def slash_open(self) -> bool:
        t = self.input.text
        return t.startswith("/") and "/" not in t[1:] and not any(c.isspace() for c in t)

    def slash_key(self, key) -> bool:
        """Keys of the "/" menu; False = let the chat input handle it."""
        name = key.name or ""
        item = self.slash.selected()
        if name in ("KEY_UP", "KEY_DOWN"):
            self.slash.move(-1 if name == "KEY_UP" else 1)
        elif name == "KEY_ESCAPE":
            self.input.set("")
        elif name == "KEY_TAB" or str(key) == "\t":
            if item:
                self.input.set(item.value + " ")
        elif is_enter(key):
            if item and self.input.text.lower() not in COMMANDS:  # exact command/alias wins
                self.input.set(item.value)
            self.submit()
        else:
            return False
        return True

    def submit(self) -> None:
        text = self.input.text.strip()
        if not text:
            return
        cmd, args = parse(text) if text.startswith("/") else ("", [])
        if self.turn_active() and cmd not in ALLOWED_WHILE_BUSY:
            if cmd in COMMANDS:
                self.flash = f"{cmd} is unavailable during a turn — press Esc to stop"
            elif self.session.busy and self.session.stopping:
                self.flash = "Stopping… your draft is kept"
            else:
                # Treat other input (including absolute paths) as a steering message.
                if self.steering != text:
                    self.cancel_steering()
                    self.steering = text
                    self.steering_task = self.spawn(self.submit_prompt(text, steering=True))
                self.flash = ""
            return
        if self.command is not None and not self.command.done() and cmd not in ALLOWED_WHILE_BUSY:
            self.flash = "Another command is running"
            return
        if cmd and cmd not in COMMANDS:
            self.flash = f"Unknown command: {cmd}"
            return
        if not cmd and (err := self.session.check_ready()):
            self.flash = err
            return
        self.record_input(text)
        if cmd:
            self.command = self.spawn(self.run_command(COMMANDS[cmd], args))
        else:
            self.submission = self.spawn(self.submit_prompt(text))

    def record_input(self, text: str) -> None:
        if not self.history or self.history[-1] != text:
            self.history.append(text)
        self.hist_i, self.draft = len(self.history), ""
        self.input.set("")

    async def run_command(self, handler, args: list[str]) -> None:
        try:
            await handler(self, args)
        except Exception as e:
            await self.error(f"{type(e).__name__}: {e}")

    async def submit_prompt(self, text: str, *, steering: bool = False) -> None:
        try:
            if steering and not self.session.busy:
                raise PromptNotAccepted("The turn ended before the queued prompt could be applied")
            await self.g.prompt(text)
        except PromptNotAccepted as exc:
            if not self.input.text:
                self.input.set(text)
            self.flash = str(exc)
        except Exception as exc:
            await self.error(f"{type(exc).__name__}: {exc}")
        finally:
            if steering and self.steering_task is asyncio.current_task():
                self.steering = None
                self.steering_task = None
            self.invalidate()

    async def consume_events(self, session: ActiveSession) -> None:
        while (event := await session.event()) is not None:
            d = event.data
            match event.kind:
                case "turn.started":
                    self.turn_started, self.steps, self.reasoning, self.gap_next = time.monotonic(), 0, "", True
                case "user.message":
                    text = d["text"]
                    if d["steering"]:
                        if self.input.text.strip() == text and not isinstance(self.prompt, FilePick):
                            self.record_input(text)
                        elif not self.history or self.history[-1] != text:
                            self.history.append(text)
                            self.hist_i = len(self.history)
                        if self.steering == text:
                            self.steering = None
                    self.print(lambda _, text=text: self.scr.render_user_message(text))
                    self.gap_next = True
                case "step.started":
                    self.steps += 1
                    await self.on_step_start()
                case "step.finished":
                    await self.on_step_end(d["calls"])
                case "reasoning.delta":
                    await self.on_reasoning(d["text"])
                case "agent.delta":
                    await self.on_text(d["text"])
                case "agent.message":
                    if self.md is None:
                        await self.on_text(d["text"])
                    else:
                        self.md.text = d["text"]
                        self.md.changed()
                case "call.args":
                    await self.on_call_args(d["index"], d["tool"])
                case "call.started":
                    self.on_tool_start(d["tool"])
                case "call.fn":
                    self.on_tool_event(d["name"], d["argument"])
                case "call.output":
                    if self.running is not None:
                        self.running.output(d["text"])
                case "call.finished":
                    self.on_tool_end(d)
                case "step.committed":
                    self.on_step_committed(d["status"])
                case "status.changed":
                    self.on_status(d["text"])
                case "note":
                    await self.on_note(d["text"], d["error"])
                case "turn.finished":
                    self.on_step_committed(d["status"])
                    self.md = None
                    self.turn_started, self.reasoning = None, ""
                    self.commit(force=True)
                    self.pending += self.activity_lines(dict(kind="summary", **d))
            self.invalidate()

    async def tick(self) -> None:
        """Animate spinners while a turn runs."""
        while True:
            await asyncio.sleep(0.05)
            if self.turn_started is not None:
                self.invalidate()

    # ---------------------------------------------------------------- AgentEvents
    def on_status(self, status: str | None = None) -> None:
        if status is not None:
            self.status = status
        self.invalidate()

    async def on_step_start(self) -> None:
        self.md, self.call_lines, self.step_block = None, {}, None
        self.reasoning_started = self.reasoning_ended = None
        self.reasoning = ""

    @property
    def thought(self) -> float | None:
        if self.reasoning_started is not None and self.reasoning_ended is not None:
            return self.reasoning_ended - self.reasoning_started
        return None

    async def on_reasoning(self, delta: str) -> None:
        if not delta:
            return
        now = time.monotonic()
        if self.reasoning_started is None:
            self.reasoning_started = now
        self.reasoning_ended = now
        self.reasoning += delta
        if self.call_lines:
            self.call_lines[min(self.call_lines)].thought = None
        self.invalidate()

    async def on_text(self, delta: str) -> None:
        self.reasoning = ""
        if self.md is None:
            self.md = MarkdownBlock()
            self.live.append(self.md)
            self.gap_next = True
        self.md.text += delta
        self.md.changed()
        self.invalidate()

    async def on_call_args(self, idx: int, tool: str | None) -> None:
        self.reasoning = ""
        if idx not in self.call_lines:
            line = CallLine(tool or "tool")
            self.call_lines[idx] = line
            self.add_activity_call(line)
            self.commit()
            self.on_status("writing code…")
        first = min(self.call_lines)
        thought = self.thought
        for index, call_line in self.call_lines.items():
            call_line.thought = thought if index == first else None
        self.invalidate()

    async def on_step_end(self, calls: list[dict]) -> None:
        lines = [self.call_lines[i] for i in sorted(self.call_lines)]
        for line in lines[len(calls):]:  # stream stopped before these calls completed
            line.finish(failed=True)
        for call in calls[len(lines):]:  # calls that were not streamed
            line = CallLine(call["name"])
            self.add_activity_call(line)
            lines.append(line)
        self.reasoning = ""
        if lines:
            lines[0].thought = self.thought
        self.queued = lines[:len(calls)]
        self.call_lines = {}
        if self.md is not None:
            self.md.done = True
            self.md = None
        self.commit()

    def add_activity_call(self, line: CallLine) -> None:
        if self.step_block is None:
            self.step_block = StepBlock(self.gap_next)
            self.live.append(self.step_block)
            self.gap_next = False
        self.step_block.calls.append(line)

    def on_step_committed(self, status: str) -> None:
        if self.step_block is not None:
            calls = self.step_block.calls
            executed = [call for call in calls if call.started is not None]
            self.step_block.calls = executed or calls
            for line in self.step_block.calls:
                if not line.done:
                    line.finish(failed=True)
            self.step_block.done = True
            self.step_block.failed = status != "completed"
            self.step_block = None
        self.queued, self.call_lines, self.running = [], {}, None
        self.commit()

    def on_tool_start(self, tool: str) -> None:
        line = self.queued.pop(0) if self.queued else None
        if line is None:
            line = CallLine(tool)
            self.add_activity_call(line)
        line.start()
        self.running = line
        self.commit()

    def on_tool_event(self, name: str, arg: str) -> None:
        if self.running is not None:
            self.running.event(name, arg)
            self.invalidate()

    def on_tool_end(self, result: dict) -> None:
        if (line := self.running) is not None:
            line.size = result["size"]
            line.finish(result["failed"], result["calls"], result["exit"],
                        elapsed=result.get("elapsed"), line_changes=result.get("line_changes"))
            self.running = None
        self.commit()

    async def on_note(self, text: str, error: bool = False) -> None:
        self.print(Text(text, style="red" if error else "dim italic"))
