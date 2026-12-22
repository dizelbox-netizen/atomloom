"""Validate and shorten API resume data before passing it to a CLI solver."""
from __future__ import annotations

import argparse
import json
import sys


def _strings(value):
    return isinstance(value, list) and all(isinstance(item, str) for item in value)


def _count(value):
    return type(value) is int and value >= 0


def compact_resume(data: dict, task_id: str, run_id: str) -> dict:
    if not isinstance(data, dict) or data.get("task_id") != task_id or data.get("run_id") != run_id:
        raise ValueError("resume belongs to a different task or attempt")
    if (not run_id or not isinstance(data.get("goal"), str) or not data["goal"].strip()
            or not isinstance(data.get("next_step"), str) or not data["next_step"].strip()):
        raise ValueError("resume goal or next step unavailable")
    if not _strings(data.get("constraints")) or not _strings(data.get("remaining_plan")):
        raise ValueError("resume constraints or plan unavailable")
    if not isinstance(data.get("owner_updates"), list) or not isinstance(data.get("handoff"), dict):
        raise ValueError("resume history unavailable")
    if any(not isinstance(row, dict) or not isinstance(row.get("text"), str)
           for row in data["owner_updates"]):
        raise ValueError("invalid owner update in resume")
    actions, execution = data.get("actions"), data.get("execution")
    if (not isinstance(actions, dict) or not isinstance(execution, dict)
            or execution.get("errors") != [] or not isinstance(execution.get("runs"), list)
            or not _count(execution.get("run_count"))
            or execution["run_count"] < len(execution["runs"])
            or not isinstance(execution.get("totals"), dict)):
        raise ValueError("resume action or execution state unavailable")
    if "constraints" in data["handoff"] and not _strings(data["handoff"]["constraints"]):
        raise ValueError("handoff constraints unavailable")

    def validate_action(row, state):
        if (not isinstance(row, dict) or row.get("state") != state
                or not isinstance(row.get("action"), str) or not row["action"].strip()
                or not isinstance(row.get("key"), str) or not row["key"]):
            raise ValueError("invalid action in resume")

    omitted = {}
    selected_actions = {}
    for name, state in (("pending", "needs_verification"), ("verified", "verified"),
                        ("retryable", "not_applied")):
        rows, total = actions.get(name), actions.get(name + "_count")
        # The earlier API returned all retryable actions without a count.
        if name == "retryable" and "retryable_count" not in actions and isinstance(rows, list):
            total = len(rows)
        if not isinstance(rows, list) or not _count(total) or total < len(rows) or bool(total) != bool(rows):
            raise ValueError("resume action count unavailable")
        for row in rows:
            validate_action(row, state)
        chosen = rows[-5:] if name == "verified" else rows[:5]
        selected_actions[name] = chosen
        selected_actions[name + "_count"] = total
        omitted[name + "_actions"] = total - len(chosen)
    first = actions.get("first_pending")
    if ("first_pending" not in actions and actions["pending_count"] == len(actions["pending"])
            and actions["pending"]):
        first = actions["pending"][0]
    if actions["pending_count"]:
        validate_action(first, "needs_verification")
    elif first is not None:
        raise ValueError("unexpected first pending action")
    selected_actions["first_pending"] = first

    # Constraints and the next action remain verbatim. Proof/history reduction
    # is explicit so a summary cannot be mistaken for the complete API record.
    def excerpt(value, limit=1200):
        raw = value if isinstance(value, str) else json.dumps(value, ensure_ascii=False)
        if len(raw) <= limit:
            return value
        return {"excerpt": raw[:limit], "omitted_chars": len(raw) - limit}

    for name in ("pending", "verified", "retryable"):
        selected_actions[name] = [
            {key: excerpt(value) if key in ("response", "intention", "note") else value
             for key, value in row.items()} for row in selected_actions[name]
        ]
    if first:
        selected_actions["first_pending"] = {
            key: excerpt(value) if key in ("response", "intention", "note") else value
            for key, value in first.items()}
    handoff = {}
    for key, value in data["handoff"].items():
        if key == "constraints":
            handoff[key] = value
        elif isinstance(value, list):
            handoff[key] = [excerpt(item) for item in value[:5]]
            omitted["handoff_" + key] = len(value) - len(handoff[key])
        else:
            handoff[key] = excerpt(value)
    updates = []
    for item in data["owner_updates"][-5:]:
        # Preserve kind, index and time even for a long decision. Its final
        # sentence often qualifies the request at the beginning of the note.
        text = item["text"]
        if len(text) > 1200:
            item = {**item, "text": text[:800] + "\n[…]\n" + text[-400:],
                    "omitted_chars": len(text) - 1200}
        updates.append(item)
    plan = data["remaining_plan"][:10]
    for name, rows in (("owner_updates", updates), ("remaining_plan", plan)):
        total = data.get(name + "_count", len(data[name]))
        if not _count(total) or total < len(data[name]):
            raise ValueError("invalid history count in resume")
        omitted[name] = total - len(rows)
    omitted["execution_runs"] = execution.get("run_count", len(execution.get("runs") or []))
    return {"task_id": task_id, "run_id": run_id, "goal": data["goal"],
            "constraints": data["constraints"], "next_step": data["next_step"],
            "handoff": handoff, "owner_updates": updates,
            "remaining_plan": plan, "actions": selected_actions,
            "execution": {key: value for key, value in execution.items() if key != "runs"},
            "omitted": omitted,
            "full_context": "/api/tasks/" + task_id + "/resume"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--task-id", required=True)
    parser.add_argument("--run-id", required=True)
    args = parser.parse_args()
    try:
        data = compact_resume(json.load(sys.stdin), args.task_id, args.run_id)
    except (ValueError, TypeError, KeyError, UnicodeError):
        print("resume invalid; reconciliation required", file=sys.stderr)
        return 1
    print(json.dumps(data, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
