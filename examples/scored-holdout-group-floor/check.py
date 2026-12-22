"""Validate a frozen scored candidate against disjoint synthetic cohorts."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

CLI, EXAMPLES = (Path(x).resolve(strict=True) for x in sys.argv[1:])
FIX = EXAMPLES / "scored-maintenance-lab"


def pin(path):
    return sha256(path.read_bytes()).hexdigest()


def call(*args, code=None):
    r = subprocess.run([CLI, *args], capture_output=True, timeout=15)
    if code is not None:
        assert r.returncode == 1 and not r.stdout and json.loads(r.stderr)["code"] == code
        assert b"hidden-cohort" not in r.stderr and b"hidden-case" not in r.stderr
        return None
    assert r.returncode == 0 and not r.stderr, r.stderr
    return json.loads(r.stdout)


def check(root):
    validation = FIX / "validation.json"
    vrows = json.loads(validation.read_bytes())["cases"]
    original_spec = json.loads((FIX/"spec.json").read_bytes())
    scorer = FIX/"scorer.loom.json"
    variants = []
    for name in ("restrictive", "conservative"):
        path = FIX / f"{name}.loom.json"
        variants.extend(("--candidate", name, path, pin(path)))

    def fixture(kind):
        # Independent inputs and scalar cost oracle, not derived from CLI output.
        pairs = [(9, True), (3, False), (5, False), (8, True),
                 (3, True) if kind != "balanced" else (7, False), (7, False)]
        rows = [{"id": f"hidden-case-{i}", "group": "hidden-cohort-a" if i < 4 else "hidden-cohort-b",
                 "as_of_unix": 100+i, "input": {"serial": 3000+i, "heat": heat, "gradient": 4},
                 "expected": {"alert": want}} for i, (heat, want) in enumerate(pairs)]
        if kind == "undersized":
            rows.pop()
        if kind == "reused":
            rows[-1]["input"] = vrows[0]["input"]
        path = root / f"{kind}.holdout.json"
        path.write_text(json.dumps({"schema": 1, "dataset": "maintenance", "revision": "v1", "split": "holdout", "cases": rows}))
        spec = root / f"{kind}.spec.json"
        spec.write_text(json.dumps({**original_spec, "holdout_sha256": pin(path)}))
        frozen = root / f"{kind}.artifact.json"
        chosen = call("scored-experiment-select", spec, validation, "--scorer", scorer, *variants, "--out", frozen)
        assert chosen["selection"]["winner"] == "conservative"
        assert chosen["artifact_sha256"] == pin(frozen)
        return frozen, path, rows

    for kind, status in (("imbalanced", "not_passed"), ("balanced", "passed")):
        frozen, holdout, rows = fixture(kind)
        a, h = pin(frozen), pin(holdout)
        legacy = call("scored-experiment-verify", frozen, a, holdout)
        got = call("scored-experiment-verify-groups", frozen, a, holdout)
        by_group = {}
        for row in rows:
            prediction = row["input"]["heat"] > 6
            expected = row["expected"]["alert"]
            score = 10 if prediction == expected else (8 if prediction else 1)
            by_group.setdefault(row["group"], []).append(score)
        floor = original_spec["holdout_min_mean"]
        failures = sum(sum(scores) < len(scores)*floor for scores in by_group.values())
        full_score = sum(map(sum, by_group.values()))
        assert legacy["total_score"] == full_score and legacy["status"] == "passed"
        assert got == {"schema": 1, "status": status, "plan_sha256": legacy["plan_sha256"],
                       "scorer_plan_sha256": original_spec["scorer"]["plan_sha256"], "artifact_sha256": a,
                       "holdout_sha256": h, "cases": len(rows), "groups": len(by_group),
                       "failing_groups": failures, "pooled_passed": True}
        assert (a, h) == (pin(frozen), pin(holdout))
        edited = root/"tampered.json"
        edited.write_bytes(holdout.read_bytes()+b" ")
        call("scored-experiment-verify-groups", frozen, a, edited, code="conflict")
        call("scored-experiment-verify-groups", frozen, "0"*64, root/"not-read.json", code="conflict")
    for kind, code in (("undersized", "invalid_input"), ("reused", "conflict")):
        frozen, holdout, _ = fixture(kind)
        call("scored-experiment-verify-groups", frozen, pin(frozen), holdout, code=code)
    print("Frozen scored holdout: pooled pass can hide one group miss; equality passes; stale, reused, and undersized suites refuse.")


with TemporaryDirectory(prefix="atomloom-frozen-group-floor-") as tmp:
    check(Path(tmp))
