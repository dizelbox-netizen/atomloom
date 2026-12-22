"""Compare two isolated versions of the same synthetic Hub operation."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

cli, examples = (Path(p).resolve(strict=True) for p in sys.argv[1:])
target = examples / "hub-pack-review/inspection.pack.json"
mapper = examples / "pinned-map/mapper.pack.json"
lookup = mapper.with_name("lookup.pack.json")
key = "local.review.describe_amount@1.0.0"


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run(*args, error=None):
    p = subprocess.run([cli, *args], capture_output=True, timeout=20)
    assert b"do-not-disclose" not in p.stdout + p.stderr
    assert b"withheld-formula-literal" not in p.stdout + p.stderr
    if error is not None:
        assert p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == error
        return None
    assert p.returncode == 0 and not p.stderr, p.stderr
    return json.loads(p.stdout)


def packs(flag, *sources):
    return [part for p in sources for part in (flag, p, sha(p))]


def review(dependency):
    receipt = run("hub-pack-review", "--profile", "v1", "--target", target, sha(target),
                  *packs("--pack", mapper, dependency))
    return next(r["plan_sha256"] for r in receipt["operations"] if r["key"] == key)


with TemporaryDirectory(prefix="atomloom-hub-operation-") as tmp:
    root = Path(tmp)
    revised = root / "do-not-disclose.lookup.pack.json"
    data = json.loads(lookup.read_bytes())
    data["operations"]["local.lookup.read@1.0.0"]["steps"][0]["with"]["field"]["value"] = "revised"
    revised.write_text(json.dumps(data), encoding="utf-8")
    before, after = review(lookup), review(revised)
    cases = root / "do-not-disclose.cases.json"
    cases.write_text(json.dumps([
        {"case_id": "do-not-disclose-max", "input": {"item": {"amount": 9223372036854775807,
            "revised": 9223372036854775806}}, "expected": {"record": {"amount": 9223372036854775807,
            "origin": "withheld-formula-literal"}}},
        {"case_id": "do-not-disclose-min", "input": {"item": {"amount": -9223372036854775808,
            "revised": -9223372036854775808}}, "expected": {"record": {"amount": -9223372036854775808,
            "origin": "withheld-formula-literal"}}},
    ]), encoding="utf-8")
    argv = ["compare-hub-pack-operation", "--profile", "v1", "--operation", key, "--cases", cases, sha(cases),
            "--baseline", target, sha(target), before, *packs("--baseline-pack", mapper, lookup),
            "--candidate", target, sha(target), after, *packs("--candidate-pack", mapper, revised)]
    assert run(*argv) == {
        "schema": 1, "operation": key, "baseline_plan_sha256": before, "candidate_plan_sha256": after,
        "cases_sha256": sha(cases), "regressions": 1, "improvements": 0,
        "cases": [{"case_index": 0, "baseline": "correct", "candidate": "wrong"},
                  {"case_index": 1, "baseline": "correct", "candidate": "correct"}],
    }
    for i in (7, 11, 21):
        arguments = argv[:]
        arguments[i] = "0" * 64
        run(*arguments, error="conflict")
    args = argv[:]
    args[4] = "local.mapper.item@1.0.0"
    run(*args, error="conflict")
    args = argv[:]
    cases.write_text(json.dumps([{"case_id": "do-not-disclose-mistyped", "input": {"item": 0},
                                  "expected": {"record": {}}}]), encoding="utf-8")
    args[7] = sha(cases)
    run(*args, error="invalid_input")

print("Hub operation cases: isolated exact pinned revisions, one observed regression, one agreement, and redacted refusals.")
