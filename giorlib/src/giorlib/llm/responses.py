"""OpenAI Responses API backend."""
from __future__ import annotations

from giorlib.llm.base import Backend, StreamSink, with_tool_images
from giorlib.metrics import active_step


def _images_msg(images: list[dict]) -> dict:
    parts: list[dict] = [{"type": "input_text", "text": "Images attached with view(): "
                          + ", ".join(i["name"] for i in images)}]
    parts += [{"type": "input_image", "image_url": f"data:{i['mime']};base64,{i['data']}"}
              for i in images]
    return {"role": "user", "content": parts}


def to_input(history: list[dict]) -> list[dict]:
    out: list[dict] = []
    for m in with_tool_images(history, _images_msg):
        if m["role"] == "assistant":
            if raw := (m.get("raw") or {}).get("responses"):
                out.extend(raw)  # exact replay (keeps reasoning items etc.)
                continue
            if m.get("content"):
                out.append({"role": "assistant", "content": m["content"]})
            for c in m.get("tool_calls", []):
                out.append({"type": "function_call", "call_id": c["id"],
                            "name": c["name"], "arguments": c["arguments"]})
        elif m["role"] == "tool":
            out.append({"type": "function_call_output", "call_id": m["call_id"], "output": m["content"]})
        else:
            out.append({"role": m["role"], "content": m["content"]})
    return out


class ResponsesBackend(Backend):
    async def step(self, history: list[dict], sink: StreamSink) -> dict | None:
        extra = {}
        if self.effort:
            extra["reasoning"] = {"effort": self.effort}
            if self.effort != "none":
                extra["reasoning"]["summary"] = "auto"  # stream reasoning summaries to the UI
        tools = [{"type": "function", **t} for t in self.tool_schemas]
        stream = await self.client.responses.create(
            model=self.model, instructions=self.system, input=to_input(history), tools=tools,
            stream=True, store=False, **extra,
        )
        metrics = active_step.get()
        content, args, names, output = "", {}, {}, None
        reasoning_separator = ""
        try:
            async for ev in stream:
                t = ev.type
                if metrics is not None and t in ("response.completed", "response.incomplete", "response.failed"):
                    metrics.capture_usage(getattr(ev.response, "usage", None), "input_tokens", "output_tokens")
                if sink.stop_requested:
                    break
                if metrics is not None and (
                    t in ("response.output_text.delta", "response.function_call_arguments.delta",
                          "response.function_call_arguments.done")
                    or (t == "response.output_item.added" and ev.item.type == "function_call")
                ):
                    metrics.first_output()
                if t == "response.output_text.delta":
                    content += ev.delta
                    await sink.on_text(ev.delta)
                elif t in ("response.reasoning_summary_text.delta", "response.reasoning_text.delta"):
                    if ev.delta:
                        await sink.on_reasoning(reasoning_separator + ev.delta)
                        reasoning_separator = ""
                elif t == "response.reasoning_summary_part.added" and ev.summary_index > 0:
                    reasoning_separator = "\n\n"
                elif t == "response.output_item.added" and ev.item.type == "function_call":
                    i = ev.output_index
                    args[i], names[i] = "", ev.item.name
                    await sink.on_call_args(i, names[i], "")
                elif t == "response.function_call_arguments.delta":
                    i = ev.output_index
                    args[i] = args.get(i, "") + ev.delta
                    await sink.on_call_args(i, names.get(i, ""), args[i])
                elif t == "response.function_call_arguments.done":
                    i = ev.output_index
                    args[i] = ev.arguments
                    await sink.on_call_args(i, names.get(i, ""), ev.arguments)
                elif t == "response.completed":
                    output = ev.response.output
                elif t in ("response.failed", "error"):
                    err = getattr(getattr(ev, "response", None), "error", None) or getattr(ev, "message", ev)
                    raise RuntimeError(str(err))
        finally:
            await stream.close()
        if sink.stop_requested:
            return {"role": "assistant", "content": content} if content else None
        if output is None:
            raise ConnectionError("stream ended without response.completed")
        items = [o.model_dump(exclude_none=True) for o in output]
        for it in items:  # drop read-only fields some servers reject on input
            it.pop("status", None)
        msg: dict = {"role": "assistant", "content": content or None, "raw": {"responses": items}}
        calls = [{"id": o.call_id, "name": o.name, "arguments": o.arguments}
                 for o in output if o.type == "function_call"]
        if calls:
            msg["tool_calls"] = calls
        return msg
