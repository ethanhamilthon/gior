"""Slash commands. Without arguments they open inline pickers / questions;
arguments are optional shortcuts.

Add a command = write `async def cmd_x(app, args)` and register it in COMMANDS.
"""
from __future__ import annotations

import re, shlex
from typing import TYPE_CHECKING, Awaitable, Callable

from giorlib import EFFORTS, Provider
from giortui.prompts import Item

if TYPE_CHECKING:
    from giortui.app import AgentApp

Handler = Callable[["AgentApp", list[str]], Awaitable[None]]
ADD = "\x00add"

# name, base url, proto
PRESETS = [
    ("openai", "https://api.openai.com/v1", "responses"),
    ("openrouter", "https://openrouter.ai/api/v1", "chat"),
    ("anthropic", "https://api.anthropic.com/v1/", "chat"),
    ("gemini", "https://generativelanguage.googleapis.com/v1beta/openai/", "chat"),
    ("groq", "https://api.groq.com/openai/v1", "chat"),
    ("deepseek", "https://api.deepseek.com/v1", "chat"),
    ("ollama", "http://localhost:11434/v1", "chat"),
    ("lmstudio", "http://localhost:1234/v1", "chat"),
    ("vllm", "http://localhost:8000/v1", "chat"),
]
EFFORT_HINTS = {
    "none": "no reasoning", "minimal": "fastest", "low": "", "medium": "balanced",
    "high": "deeper", "xhigh": "maximum (few models)",
}
PROTO_ITEMS = [
    Item("chat", "chat", "Chat Completions — works with almost every provider"),
    Item("responses", "responses", "Responses API — OpenAI, keeps reasoning between steps"),
]


# ---------------------------------------------------------------- /connect
async def cmd_connect(app: "AgentApp", args: list[str]) -> None:
    """/connect · /connect <name> · /connect add · /connect edit <name> · /connect rm <name>"""
    store = app.g.provider
    sub, name = (args + ["", ""])[:2]
    if sub in ("edit", "rm"):
        if not (p := store.get(name)):
            return await app.error(f"No provider {name!r}" if name else f"Usage: /connect {sub} <name>")
        if sub == "rm":
            store.delete(p.name)
            if app.session.info.provider == p.name:
                await app.session.set_provider(None)
            app.on_status()
            return await app.info(f"Deleted provider **{p.name}**")
        if p2 := await _provider_wizard(app, p):
            await _use_provider(app, p2)
        return
    if sub == "add":
        if p := await _provider_wizard(app):
            await _use_provider(app, p)
        return
    if sub:  # shortcut: /connect <name>
        if not (p := store.get(sub)):
            return await app.error(f"No provider {sub!r}")
        return await _use_provider(app, p)

    items = [Item(p.name, p.name, f"{p.base or 'default'} · {p.proto} · key {p.masked_key()}")
             for p in store.list()]
    items.append(Item(ADD, "＋ Add provider…", pinned=True))
    pick = await app.pick("Connect provider", items, current=app.session.info.provider)
    if pick is None:
        return
    if pick == ADD:
        if p := await _provider_wizard(app):
            await _use_provider(app, p)
    elif p := store.get(pick):
        await _use_provider(app, p)


async def _provider_wizard(app: "AgentApp", existing: Provider | None = None) -> Provider | None:
    """Asks one question at a time; Esc cancels the whole wizard."""
    store = app.g.provider
    if existing:
        name, base, proto, key = existing.name, existing.base or "", existing.proto, existing.key or ""
        title = f"Edit provider “{name}”"
    else:
        items = [Item(n, n, f"{b} · {pr}") for n, b, pr in PRESETS]
        items.append(Item("custom", "Custom (any OpenAI-compatible URL)…", pinned=True))
        pick = await app.pick("Add provider: choose a preset", items)
        if pick is None:
            return None
        preset = next((x for x in PRESETS if x[0] == pick), None)
        name, base, proto = preset if preset else ("", "", "chat")
        key = ""
        if store.get(name):  # avoid clobbering an existing provider
            name = next(f"{name}-{i}" for i in range(2, 99) if not store.get(f"{name}-{i}"))
        title = "Add provider"

    def valid_name(v: str) -> str | None:
        if not re.fullmatch(r"[\w.-]+", v):
            return "Use letters, digits, '-', '_' or '.'"
        if store.get(v):
            return f"Provider {v!r} already exists"
        return None

    def valid_url(v: str) -> str | None:
        return None if not v or re.match(r"https?://", v) else "Must start with http:// or https://"

    if not existing:
        name = await app.ask(f"{title} · Name", help="Short name to refer to this provider.",
                             default=name, validate=valid_name)
        if name is None:
            return None
    base = await app.ask(f"{title} · Base URL (optional)", default=base, placeholder="https://…/v1",
                         help="OpenAI-compatible API endpoint. Empty = api.openai.com.",
                         validate=valid_url)
    if base is None:
        return None
    key = await app.ask(f"{title} · API key (optional)", default=key, placeholder="sk-… or $ENV_VAR",
                        password=not key.startswith("$"),
                        help="Paste the key, or reference an env var like $ENV_VAR "
                             "(then only the name is stored). Empty for local servers.")
    if key is None:
        return None
    proto = await app.pick(f"{title} · API protocol", PROTO_ITEMS, current=proto)
    if proto is None:
        return None
    p = existing or Provider(name)
    p.base, p.key, p.proto = base or None, key or None, proto
    store.save(p)
    return p


async def _use_provider(app: "AgentApp", p: Provider) -> None:
    changed = app.session.info.provider != p.name
    await app.session.set_provider(p.name)
    app.on_status()
    await app.info(f"Connected to **{p.name}** (`{p.base or 'api.openai.com'}`, {p.proto})")
    if changed or not app.session.info.model:  # models are provider-specific
        await cmd_model(app, [])


# ---------------------------------------------------------------- /model
async def cmd_model(app: "AgentApp", args: list[str]) -> None:
    agent = app.session
    if args:
        model = args[0]
    else:
        p = agent.provider
        if p is None:
            return await app.error("No provider — use /connect first")
        app.on_status("loading models…")
        try:
            items = [Item(m, m) for m in await app.g.provider.models(p)]
        except Exception as e:
            items = []
            error = f"Could not load models: {type(e).__name__}: {e}"
        else:
            error = ""
        finally:
            app.on_status("ready")
        model = await app.pick(f"Model · {p.name}", items, current=agent.info.model,
                               allow_custom=True, error=error,
                               placeholder="type to filter or enter a model id…")
        if model is None:
            return
    agent.set_model(model)
    app.on_status()
    await app.info(f"Model: **{model}**")


# ---------------------------------------------------------------- /effort
async def cmd_effort(app: "AgentApp", args: list[str]) -> None:
    agent = app.session
    if args:
        v = args[0].lower()
        if v not in (*EFFORTS, "default", "off"):
            return await app.error(f"Unknown effort {v!r}")
    else:
        items = [Item("default", "default", "don't send — provider decides")]
        items += [Item(e, e, EFFORT_HINTS.get(e, "")) for e in EFFORTS]
        v = await app.pick("Reasoning effort", items, current=agent.info.effort or "default")
        if v is None:
            return
    agent.set_effort(None if v in ("default", "off") else v)
    app.on_status()
    await app.info(f"Effort: **{agent.info.effort or 'default'}**")


# ---------------------------------------------------------------- misc
async def cmd_quit(app: "AgentApp", args: list[str]) -> None:
    app.exit()


async def cmd_new(app: "AgentApp", args: list[str]) -> None:
    current = app.session.info
    saved = await app.g.session.get(current.id)
    sid = (await app.g.session.new(current.cwd, inherit=current.id)
           if saved.transcript else current.id)
    await app.activate(sid, reason="new")
    app.clear()
    app.on_status("ready")


async def cmd_rename(app: "AgentApp", args: list[str]) -> None:
    if args:
        return await app.error("Usage: /rename")
    title = await app.ask(
        "Rename session", default=app.session.info.title or "", placeholder="Session title",
        validate=lambda text: None if len(text.strip().splitlines()) == 1
        else "Enter a non-empty, single-line title.",
    )
    if title is not None:
        app.session.rename(title)


async def cmd_resume(app: "AgentApp", args: list[str]) -> None:
    if args:
        return await app.error("Usage: /resume")
    agent = app.session
    sessions = await app.g.session.list(limit=None, cwd=app.g.cwd, resumable_from=agent.info.id)
    if not sessions:
        return await app.info("No previous sessions in this directory")
    items = [Item(s.id, f"#{s.id} · {s.title or 'Untitled'}",
                  " · ".join(x for x in (s.model, s.updated_at) if x)) for s in sessions]
    sid = await app.pick("Resume session", items)
    if sid is None:
        return
    saved = await app.g.session.get(sid)
    if not saved.transcript:
        return await app.error(f"Session #{sid} is empty")
    await app.activate(sid, reason="resume")
    app.show_resumed_session(saved)
    app.on_status("ready")


COMMANDS: dict[str, Handler] = {
    "/quit": cmd_quit, "/q": cmd_quit, "/exit": cmd_quit,
    "/new": cmd_new,
    "/resume": cmd_resume,
    "/rename": cmd_rename,
    "/connect": cmd_connect,
    "/model": cmd_model,
    "/effort": cmd_effort,
}
ALLOWED_WHILE_BUSY = {"/quit", "/q", "/exit"}
# shown in the "/" menu (aliases stay hidden)
MENU = [
    Item("/connect", "/connect", "choose or add a provider"),
    Item("/model", "/model", "switch model"),
    Item("/effort", "/effort", "reasoning effort"),
    Item("/new", "/new", "start a new session"),
    Item("/resume", "/resume", "resume a saved session"),
    Item("/rename", "/rename", "rename the current session"),
    Item("/quit", "/quit", "exit"),
]


def parse(text: str) -> tuple[str, list[str]]:
    try:
        parts = shlex.split(text)
    except ValueError:
        parts = text.split()
    return parts[0].lower(), parts[1:]
