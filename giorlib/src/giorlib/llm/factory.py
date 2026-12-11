from __future__ import annotations

from openai import AsyncOpenAI, DefaultAsyncHttpxClient

from giorlib.llm.base import Backend
from giorlib.llm.chat import ChatBackend
from giorlib.llm.responses import ResponsesBackend
from giorlib.metrics import active_step
from giorlib.store.models import Provider

BACKENDS: dict[str, type[Backend]] = {"chat": ChatBackend, "responses": ResponsesBackend}


async def _measure_request(request) -> None:
    if (metrics := active_step.get()) is not None and request.method == "POST":
        # The SDK has already serialized the JSON. Do not re-encode or retain it.
        size = request.headers.get("content-length")
        metrics.request_bytes = int(size) if size and size.isdecimal() else None


def make_client(p: Provider) -> AsyncOpenAI:
    key = p.resolved_key()
    headers = dict(p.headers)
    # The SDK requires Authorization while building a request. Strip the
    # internal placeholder at the transport boundary for a keyless provider.
    async def without_authorization(request):
        if "Authorization" in request.headers:
            del request.headers["Authorization"]

    hooks = [_measure_request]
    if not key and not any(name.lower() == "authorization" for name in headers):
        hooks.append(without_authorization)
    http = DefaultAsyncHttpxClient(event_hooks={"request": hooks})
    client = AsyncOpenAI(base_url=p.base or "https://api.openai.com/v1", api_key=key or "none",
                         admin_api_key="", organization="", project="", webhook_secret="",
                         default_headers=headers, http_client=http, max_retries=0)
    client.organization = client.project = None
    # The SDK merges OPENAI_CUSTOM_HEADERS even with explicit default_headers.
    # Restore only the chosen provider's defaults; covered by wire-level tests.
    client._custom_headers = headers
    return client


def make_backend(client: AsyncOpenAI, proto: str, model: str, effort: str | None,
                 system: str, tools: list[dict]) -> Backend:
    cls = BACKENDS.get(proto)
    if cls is None:
        raise ValueError(f"unknown proto {proto!r}, expected one of {list(BACKENDS)}")
    return cls(client, model, effort, system, tools)


async def list_models(p: Provider) -> list[str]:
    client = make_client(p)
    try:
        return sorted([m.id async for m in client.models.list()])
    finally:
        await client.close()
