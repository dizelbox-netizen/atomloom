"""Run a reviewed synthetic assistant task and export its editable Studio workspace."""

from __future__ import annotations

import argparse
import asyncio
from hashlib import sha256
import json
from pathlib import Path
import tempfile

from atomloom import AsyncEngine, EngineError
from atomloom.reviewed_catalog import ReviewedFormula, TypedGoal, select_reviewed

INTENT = "new-open-items"
INPUTS = {"before": "records", "now": "records"}
OUTPUTS = {"items": "records", "count": "int64"}
REVIEW_PIN = "5969bb8c93ba3779e111c41fda46cb5513fa57b5523d236755c77dfd716c5639"


async def bridge(binary: Path, root: Path, destination: Path):
    if destination.exists() or destination.is_symlink():
        raise EngineError("conflict")
    review_source = (root / "evaluated-worker-handoff" / "native-review.json").read_bytes()
    if sha256(review_source).hexdigest() != REVIEW_PIN:
        raise EngineError("conflict")
    review = json.loads(review_source)
    source = (root / "new-open-items" / "flow.loom.json").read_bytes()
    if sha256(source).hexdigest() != review["candidate_sha256"]:
        raise EngineError("conflict")
    formula = json.loads(source)
    synthetic_job = json.loads((root / "evaluated-worker-handoff" / "job.json").read_bytes())
    inputs = synthetic_job["input"]
    reviewed_job = (json.dumps({
        "schema": 1, "id": "approved-b", "max_attempts": 2,
        "formula": formula, "inputs": inputs,
    }, sort_keys=True, separators=(",", ":")) + "\n").encode("utf-8")
    if sha256(reviewed_job).hexdigest() != review["job_sha256"]:
        raise EngineError("conflict")
    pin = review["plan_sha256"]
    port_map = TypedGoal(INTENT, INPUTS, OUTPUTS)
    entry = ReviewedFormula("b-reviewed", INTENT, INPUTS, OUTPUTS, source, review["candidate_sha256"], pin)
    engine = AsyncEngine(binary)
    match = await select_reviewed(engine, [entry], port_map, inputs)
    if (match.status, match.formula_id, match.plan_sha256) != ("review_candidate", entry.id, pin):
        raise EngineError("invalid_version")
    rendered = await engine.render_text(formula)
    if rendered["plan_hash"] != pin:
        raise EngineError("invalid_version")
    snapshot = json.dumps(inputs, ensure_ascii=False, allow_nan=False, separators=(",", ":"))
    workspace = (json.dumps({"format": "atomloom.studio.workspace", "version": 1,
                             "formula": rendered["source"], "inputs": snapshot},
                            ensure_ascii=False, indent=2) + "\n").encode("utf-8")

    artifact_pin = sha256(workspace).hexdigest()
    # Compile and type-check the exact transport bytes before running or exporting locally.
    with tempfile.TemporaryDirectory(prefix="atomloom-bridge-review-") as directory:
        candidate = Path(directory) / "workspace.json"
        candidate.write_bytes(workspace)
        if (await engine.check_workspace(candidate, expect_workspace=artifact_pin))["plan_hash"] != pin:
            raise EngineError("invalid_version")
        result = await engine.run_pinned(formula, inputs, expect_plan=pin)
        if await engine.run_workspace(candidate, expect_plan=pin, expect_workspace=artifact_pin) != result:
            raise EngineError("conflict")
        if candidate.read_bytes() != workspace:
            raise EngineError("conflict")
    with destination.open("xb") as output:
        output.write(workspace)
    return {"state": "local_preview", "formula_id": entry.id, "plan_hash": pin,
            "workspace_sha256": artifact_pin, "outputs": result}


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--examples", type=Path, default=Path(__file__).resolve().parent.parent)
    p.add_argument("--out", type=Path, required=True, help="new local Studio workspace file")
    a = p.parse_args()
    try:
        out = asyncio.run(bridge(a.binary.resolve(strict=True), a.examples, a.out))
    except (EngineError, FileExistsError) as exc:
        print(json.dumps({"state": "rejected", "code": exc.code if isinstance(exc, EngineError) else "conflict"}))
        return 1
    print(json.dumps(out, ensure_ascii=False, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
