"""Combine sequential tool-call activity into one model-step summary."""


def summarize(calls: list[dict]) -> dict:
    counts: dict[str, int] = {}
    changes: dict[str, tuple[int, int]] = {}
    thought = exit_code = None
    for call in calls:
        if thought is None:
            thought = call.get("thought")
        if call.get("exit") is not None:
            exit_code = call["exit"]
        for name, count in (call["calls"] or {call["tool"]: 1}).items():
            counts[name] = counts.get(name, 0) + count
        for name, (removed, added) in call.get("line_changes", {}).items():
            old, new = changes.get(name, (0, 0))
            changes[name] = old + removed, new + added
    return dict(tool=calls[0]["tool"], calls=counts, thought=thought, exit=exit_code,
                failed=any(call["failed"] for call in calls),
                elapsed=sum(call["elapsed"] or 0 for call in calls),
                size=sum(call["size"] for call in calls), line_changes=changes)
