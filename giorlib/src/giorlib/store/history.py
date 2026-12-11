"""Project stored records into the flat conversation used by clients and adapters."""
from collections.abc import Iterable


def flatten(records: Iterable[tuple[str, str, dict, dict | None]], *, public: bool = False) -> list[dict]:
    result: list[dict] = []
    for mid, kind, payload, private in records:
        if kind == "call":
            result[-1].setdefault("tool_calls", []).append({
                "id": payload["call_id"], "name": payload["name"], "arguments": payload["arguments"],
            })
            continue
        if kind == "image":
            if result and result[-1]["role"] == "tool" and result[-1]["call_id"] == payload.get("call_id"):
                paths = result[-1].setdefault("image_paths", [])
                if not public and "compress" in payload:
                    result[-1].setdefault("_image_modes", {})[str(len(paths))] = payload["compress"]
                paths.append(payload["path"])
            continue
        if kind == "reasoning":
            continue
        data = dict(payload)
        data["role"] = {"user": "user", "agent": "assistant", "output": "tool"}[kind]
        if public:
            data["message_id"] = mid
        elif private:
            data.update(private)
        result.append(data)
    return result


def for_model(history: list[dict], origin: list) -> list[dict]:
    """Drop orphaned calls/outputs and replay private items only for their origin."""
    result = []
    index = 0
    while index < len(history):
        message = dict(history[index])
        index += 1
        if message.pop("_origin", None) != origin:
            message.pop("raw", None)
        if message["role"] == "tool":
            continue  # not immediately preceded by its assistant call batch
        if calls := message.get("tool_calls"):
            outputs = {}
            while index < len(history) and history[index]["role"] == "tool":
                output = history[index]
                outputs[output["call_id"]] = output
                index += 1
            matched = [call for call in calls if call["id"] in outputs]
            if len(matched) != len(calls):
                message.pop("raw", None)
                message.pop("tool_calls", None)
                if matched:
                    message["tool_calls"] = matched
            if message.get("content") or matched:
                result.append(message)
                result.extend(outputs[call["id"]] for call in matched)
        elif message["role"] != "assistant" or message.get("content") or message.get("raw"):
            result.append(message)
    return result
