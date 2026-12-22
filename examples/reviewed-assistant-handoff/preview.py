"""Select and check reviewed synthetic work without executing the intended job."""
from __future__ import annotations

import asyncio
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory

import atomloom
from atomloom import AsyncEngine, Engine, EngineError
from atomloom.reviewed_catalog import CandidateRejection, ReviewedFormula, TypedGoal, select_reviewed

REVIEW_PIN = "5969bb8c93ba3779e111c41fda46cb5513fa57b5523d236755c77dfd716c5639"
INTENT = "new-open-items"
INPUTS = {"before": "records", "now": "records"}
OUTPUTS = {"items": "records", "count": "int64"}


def require(condition, message):
    if not condition:
        raise SystemExit(message)


class SelectionOnly(AsyncEngine):
    def __init__(self, binary):
        super().__init__(binary)
        self.operations = []

    async def _call(self, op, payload):
        require(op in ("validate", "explain"), "selection attempted a non-inspection operation")
        self.operations.append(op)
        return await super()._call(op, payload)


class ReviewOnly(Engine):
    def __init__(self, binary):
        super().__init__(binary)
        self.operations = []

    def _call(self, args, *, strict_json=False):
        require(args[0] == "verify-local-handoff", "verifier attempted execution or submission")
        self.operations.append(args[0])
        return super()._call(args, strict_json=strict_json)


def job_bytes(candidate, inputs):
    return (json.dumps({
        "schema": 1, "id": "approved-b", "max_attempts": 2,
        "formula": candidate, "inputs": inputs,
    }, sort_keys=True, separators=(",", ":")) + "\n").encode("utf-8")


async def preview(binary, sources):
    fixtures = sources / "evaluated-worker-handoff"
    candidate = sources / "new-open-items" / "flow.loom.json"
    review = fixtures / "native-review.json"
    review_bytes = review.read_bytes()
    require(sha256(review_bytes).hexdigest() == REVIEW_PIN, "synthetic local review pin changed")
    manifest = json.loads(review_bytes)
    verified_source = candidate.read_bytes()
    require(sha256(verified_source).hexdigest() == manifest["candidate_sha256"],
            "synthetic reviewed source bytes changed")
    plan = manifest["plan_sha256"]
    stale = verified_source.replace(b"records.count@1.0.0", b"records.count@999.0.0", 1)
    require(stale != verified_source, "could not construct the intentionally stale catalog entry")
    catalog = [
        ReviewedFormula("a-stale", INTENT, INPUTS, OUTPUTS, stale, sha256(stale).hexdigest(), plan),
        ReviewedFormula("b-reviewed", INTENT, INPUTS, OUTPUTS, verified_source,
                        manifest["candidate_sha256"], plan),
    ]
    wanted = TypedGoal(INTENT, INPUTS, OUTPUTS)
    source_job = json.loads((fixtures / "job.json").read_bytes())["input"]
    require(source_job["now"][0]["source_revision"] == (1 << 63) - 1,
            "demo lost its exact high int64 input")
    changed = deepcopy(source_job)
    changed["now"][0]["source_revision"] -= 1

    selector = SelectionOnly(binary)
    chosen = await select_reviewed(selector, catalog, wanted, source_job)
    require(chosen.status == "review_candidate" and chosen.formula_id == "b-reviewed"
            and chosen.plan_sha256 == plan
            and chosen.rejections == (CandidateRejection("a-stale", "invalid_version"),),
            "selector failed to distinguish exact and stale formulas")
    # The edited job still has the same typed shape. Selection is
    # intentionally not a substitute for checking the reviewed job bytes.
    require(await select_reviewed(selector, catalog, wanted, changed) == chosen,
            "typed job edit unexpectedly changed the compatible formula")
    require(selector.operations == ["validate", "validate", "explain"] * 2,
            "selection did not use only native validate/explain")

    verifier = ReviewOnly(binary)
    contract, oracle = fixtures / "goal.json", fixtures / "oracle.json"
    intended = job_bytes(json.loads(verified_source), source_job)
    altered = job_bytes(json.loads(verified_source), changed)
    require(sha256(intended).hexdigest() == manifest["job_sha256"] and altered != intended,
            "the staged job does not match the existing synthetic local review")
    with TemporaryDirectory(prefix="atomloom-preview-jobs-") as directory:
        scratch = Path(directory)
        job = scratch / "reviewed-job.json"
        changed_job = scratch / "changed-job.json"
        job.write_bytes(intended)
        changed_job.write_bytes(altered)
        checked = verifier.verify_local_handoff(
            contract, candidate, oracle, job, review=review, sha256=REVIEW_PIN,
        )
        require(checked["status"] == "review_checked"
                and checked["plan_sha256"] == chosen.plan_sha256 and checked["case_count"] == 3,
                "selected plan did not match the exact handoff verification")
        try:
            verifier.verify_local_handoff(
                contract, candidate, oracle, changed_job, review=review, sha256=REVIEW_PIN,
            )
        except EngineError as error:
            require(error.code == "conflict", "incorrect changed-job rejection")
        else:
            raise SystemExit("changed job unexpectedly passed the reviewed byte checks")
        require(set(scratch.iterdir()) == {job, changed_job}
                and job.read_bytes() == intended and changed_job.read_bytes() == altered
                and verifier.operations == ["verify-local-handoff"] * 2,
                "preflight changed its inputs or tried a non-review operation")
    return {
        "state": "review_only", "selected": chosen.formula_id,
        "plan_sha256": chosen.plan_sha256, "stale_candidate": "invalid_version",
        "oracle_cases": checked["case_count"], "changed_job": "conflict",
    }


def main():
    require(len(sys.argv) == 3, "usage: preview.py BUILT_ATOMLOOM STAGED_EXAMPLES")
    package = Path(atomloom.__file__).resolve()
    require(package.is_relative_to(Path(sys.prefix).resolve()) and "site-packages" in package.parts,
            "use an installed SDK wheel in a fresh environment")
    binary, sources = (Path(arg).resolve(strict=True) for arg in sys.argv[1:])
    print(json.dumps(asyncio.run(preview(binary, sources)), sort_keys=True))


if __name__ == "__main__":
    main()
