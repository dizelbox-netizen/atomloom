"""Local, pure preview around the installed SDK. No assistant or connectors."""

from __future__ import annotations

import argparse
import asyncio
import json
import re
from copy import deepcopy
from pathlib import Path
from types import MappingProxyType
from typing import Any, Mapping

from atomloom import AsyncEngine, EngineError

ROOT = Path(__file__).resolve().parent
# Locally reviewed fixture IDs, never interpreted as file paths or formulas.
REVIEWED = MappingProxyType({"review-queue": ("flow.loom.json", "input.json")})


async def preview(
    engine: AsyncEngine, task_id: str, inputs: Mapping[str, Any] | None = None,
) -> dict[str, Any]:
    files = REVIEWED.get(task_id)
    if files is None:
        raise EngineError("unknown_task", stage="select")
    formula_file, demo_input_file = files
    formula = json.loads((ROOT / formula_file).read_bytes())
    # Bind validation and execution to the same inputs, even if the caller
    # edits its original nested records while awaiting the subprocess.
    snapshot = (
        json.loads((ROOT / demo_input_file).read_bytes())
        if inputs is None
        else deepcopy(dict(inputs))
    )
    validation = await engine.validate(formula, snapshot)
    plan_hash = validation.get("plan_hash")
    if validation.get("inputs_checked") is not True or not isinstance(plan_hash, str) or not re.fullmatch(r"[0-9a-f]{64}", plan_hash):
        raise EngineError("invalid_engine_response")
    outputs = await engine.run_pinned(formula, snapshot, expect_plan=plan_hash)
    return {"state": "preview", "task_id": task_id, "plan_hash": plan_hash, "outputs": outputs}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, help="trusted local AtomLoom CLI")
    parser.add_argument("task_id", help="locally reviewed task ID")
    args = parser.parse_args()
    try:
        result = asyncio.run(preview(AsyncEngine(args.binary), args.task_id))
    except EngineError as exc:
        print(json.dumps({
            "state": "rejected",
            "error": {"code": exc.code, "stage": exc.stage, "node": exc.node},
        }, sort_keys=True))
        return 2 if exc.code == "unknown_task" else 1
    print(json.dumps(result, ensure_ascii=False, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
