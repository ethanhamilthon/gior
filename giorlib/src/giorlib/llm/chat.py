"""OpenAI Chat Completions backend."""
from __future__ import annotations

from openai import APIStatusError

from giorlib.llm.base import Backend, StreamSink, StreamOptionsRejected, with_tool_images
from giorlib.metrics import active_step


def _images_msg(images: list[dict]) -> dict:
    parts: list[dict] = [{"type": "text", "text": "Images attached with view(): "
                          + ", ".join(i["name"] for i in images)}]
    parts += [{"type": "image_url", "image_url": {"url": f"data:{i['mime']};base64,{i['data']}"}}
              for i in images]
    return {"role": "user", "content": parts}


def to_chat(system: str, history: list[dict]) -> list[dict]:
    out: list[dict] = [{"role": "system", "content": system}]
    for m in with_tool_images(history, _images_msg):
        if m["role"] == "assistant":
            msg: dict = {"role": "assistant", "content": m.get("content")}
            if m.get("tool_calls"):
                msg["tool_calls"] = [
                    {"id": c["id"], "type": "function",
                     "function": {"name": c["name"], "arguments": c["arguments"]}}
                    for c in m["tool_calls"]
                ]
            out.append(msg)
        elif m["role"] == "tool":
            out.append({"role": "tool", "tool_call_id": m["call_id"], "content": m["content"]})
        else:
            out.append({"role": m["role"], "content": m["content"]})
    return out


def _reasoning(delta) -> str:
    """Reasoning text of a stream delta; compatible APIs name it differently."""
    extra = getattr(delta, "model_extra", None) or {}
    for key in ("reasoning_content", "reasoning"):
        value = getattr(delta, key, None) or extra.get(key)
        if isinstance(value, str) and value:
            return value
    return ""


class ChatBackend(Backend):
    _include_usage = True

    async def step(self, history: list[dict], sink: StreamSink) -> dict | None:
        extra = {"reasoning_effort": self.effort} if self.effort else {}
        tools = [{"type": "function", "function": t} for t in self.tool_schemas]
        params = dict(model=self.model, messages=to_chat(self.system, history), tools=tools,
                      stream=True, **extra)
        try:
            stream = await self.client.chat.completions.create(
                **params, **({"stream_options": {"include_usage": True}} if self._include_usage else {})
            )
        except APIStatusError as exc:
            # Some compatible APIs reject stream_options. Only retry a parameter rejection.
            if (not self._include_usage or exc.status_code not in (400, 422)
                    or not any(field in str(exc.body).lower() for field in ("stream_options", "include_usage"))):
                raise
            self._include_usage = False
            raise StreamOptionsRejected("Provider rejected stream_options") from exc
        metrics = active_step.get()
        content, calls, finish = "", {}, None
        try:
            async for chunk in stream:
                if metrics is not None:
                    metrics.capture_usage(getattr(chunk, "usage", None), "prompt_tokens", "completion_tokens")
                if sink.stop_requested:
                    break
                if not chunk.choices:
                    continue
                choice = chunk.choices[0]
                finish = getattr(choice, "finish_reason", None) or finish
                d = choice.delta
                if reasoning := _reasoning(d):
                    await sink.on_reasoning(reasoning)
                if d.content:
                    if metrics is not None:
                        metrics.first_output()
                    content += d.content
                    await sink.on_text(d.content)
                for tc in d.tool_calls or []:
                    if metrics is not None:
                        metrics.first_output()
                    c = calls.setdefault(tc.index, {"id": "", "name": "", "arguments": ""})
                    if tc.id:
                        c["id"] = tc.id
                    if tc.function:
                        c["name"] += tc.function.name or ""
                        c["arguments"] += tc.function.arguments or ""
                    await sink.on_call_args(tc.index, c["name"], c["arguments"])
        finally:
            await stream.close()
        if sink.stop_requested:
            return {"role": "assistant", "content": content} if content else None
        if finish is None:
            raise ConnectionError("stream ended without a finish reason")
        if calls and finish not in ("tool_calls", "function_call"):
            raise RuntimeError("model did not finish its tool calls")
        msg: dict = {"role": "assistant", "content": content or None}
        if calls:
            msg["tool_calls"] = [calls[i] for i in sorted(calls)]
        return msg
