"""Offline assistant decision for an explicitly typed, synthetic quote goal."""

from __future__ import annotations

import argparse
import asyncio
import json
from pathlib import Path
import tempfile
from typing import Any, Mapping, Sequence

from atomloom import AsyncEngine, Engine, EngineError
from atomloom.reviewed_catalog import ReviewedFormula, TypedGoal, select_reviewed

FIXTURES = Path(__file__).resolve().parents[1] / "backward-expression"
DEMO_INPUT = {
    "base": {"currency": "USD", "minor": 100001},
    "fee": {"currency": "USD", "minor": 417},
    "units": 11,
}


def quote_goal() -> TypedGoal:
    return TypedGoal("flat-quote", {"base": "money", "fee": "money", "units": "int64"}, {"result": "money"})


def _evaluate_draft(engine: Engine) -> dict[str, Any]:
    # No request values are passed to learning or the independent holdout.
    with tempfile.TemporaryDirectory(prefix="atomloom-assistant-draft-") as work:
        artifact = Path(work) / "candidate.json"
        draft = engine.synthesize_expression(
            FIXTURES / "goal.json", FIXTURES / "flat-train.json",
            FIXTURES / "flat-validation.json", out=artifact,
        )
        checked = engine.verify_expression(
            artifact, FIXTURES / "flat-holdout.json", expected_sha256=draft["artifact_sha256"],
        )
        if checked["plan_sha256"] != draft["plan_sha256"]:
            raise EngineError("invalid_engine_response")
        return {
            "state": "draft_verified" if checked["passed"] else "draft_rejected",
            "plan_hash": checked["plan_sha256"],
            "cases": checked["cases"],
            "correct": checked["correct"],
        }


async def route_quote(
    reader: AsyncEngine, lab: Engine, catalog: Sequence[ReviewedFormula],
    inputs: Mapping[str, Any], *, make_draft: bool = False,
) -> dict[str, Any]:
    if type(make_draft) is not bool:
        raise EngineError("invalid_input")
    picked = await select_reviewed(reader, catalog, quote_goal(), inputs)
    if picked.status == "review_candidate":
        return {"state": "review_candidate", "formula_id": picked.formula_id, "plan_hash": picked.plan_sha256}
    if picked.status == "ambiguous":
        return {"state": "ambiguous"}
    if picked.rejections:
        # Drift/error in a matching reviewed formula is not evidence of absent coverage.
        return {"state": "catalog_review_required"}
    if not make_draft:
        return {"state": "draft_needed"}
    return await asyncio.to_thread(_evaluate_draft, lab)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, help="trusted local AtomLoom CLI")
    parser.add_argument("--draft", action="store_true", help="test one draft with the fixed offline fixtures")
    args = parser.parse_args()
    try:
        outcome = asyncio.run(route_quote(
            AsyncEngine(args.binary), Engine(args.binary), (), DEMO_INPUT, make_draft=args.draft,
        ))
    except EngineError as exc:
        print(json.dumps({"state": "rejected", "code": exc.code}, sort_keys=True))
        return 1
    print(json.dumps(outcome, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
