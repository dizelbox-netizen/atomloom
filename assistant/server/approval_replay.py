"""Replay the example with synthetic receipts. Never import the live delivery adapter."""
from __future__ import annotations

import secrets

from server import approval_skill, loom_repo as repo
from server.loom_client import LocalEngine, LoomError


def example_receipts(inputs):
    """One set of offline receipts for the whole replay and standalone block examples."""
    sha = "a" * 40
    reaction = dict(user_id=inputs["policy"]["owner_id"], post_id=inputs["event"]["id"], emoji_name="approved")
    # Only values from this fixture can enter the next iteration. Neither a
    # formula field nor a replay request is dispatched to a real connection.
    return {
        "inspect_post": dict(inspected=True), "open_mr": dict(opened=True),
        "find_approve": dict(target=dict(button="ready", sha=sha)),
        "click_approve": dict(clicked="approved"),
        "read_mr": dict(read=True, mr=dict(state="opened", sha=sha, draft=False, viewer="17", approvers=["17"])),
        "list_reactions": dict(listed=True, reactions=[]),
        "react_approved": dict(submitted=True),
        "verify_reaction": dict(checked=True, reactions=[reaction]),
        "resolve_inbox": dict(resolved=True),
    }


def example_trace(document, inputs, first, *, dependencies=None, links=None):
    """Retain the actual single-pass response and expose the continuation separately."""
    if document.get("name") != approval_skill.NAME or "observations" not in document.get("inputs", {}):
        return None
    case = approval_skill.template_v4()
    if (repo.key(inputs) != repo.key(case["sample"]) or repo.key(document) != repo.key(case["document"])
            or repo.key(first.get("outputs")) != repo.key(case["expected"])):
        return None
    observed = dict(inputs["observations"])
    operations = approval_skill.bound_operations(links or [], dependencies or [])
    trace = []
    result = first
    engine = LocalEngine()
    for expected, reply in example_receipts(inputs).items():
        request = result["outputs"].get("request")
        if not isinstance(request, dict) or request.get("step") != expected:
            raise LoomError("verification_failed", expected)
        entry = dict(step=expected, request=request, response=reply)
        if expected in operations:
            entry["operation"] = operations[expected]
        trace.append(entry)
        observed.update(reply)
        result = engine.call("simulate", document=document, input=dict(inputs, observations=observed),
                             run=secrets.token_hex(16), expect_plan=first["hash"], dependencies=dependencies)
        if (result.get("status") != "succeeded" or result.get("total") != len(document["steps"])
                or result.get("completed") != result["total"] or not isinstance(result.get("outputs"), dict)):
            raise LoomError("invalid_response")
    final = result["outputs"]
    if final.get("request") != {} or not all(final.get(k) is True for k in ("confirmed", "reacted", "resolved")):
        raise LoomError("verification_failed")
    return dict(exchanges=trace, outputs=final)
