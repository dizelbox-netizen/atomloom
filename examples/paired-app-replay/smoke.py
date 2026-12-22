"""Pair two locked pure local applications without opening sockets."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
examples = here.parent


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def call(*args, expected_error=None, raw=False):
    p = subprocess.run([cli, *args], capture_output=True, timeout=25)
    if expected_error is not None:
        assert p.returncode == 1 and not p.stdout, p
        assert json.loads(p.stderr)["code"] == expected_error, p.stderr
        return None
    assert p.returncode == 0 and not p.stderr, p.stderr
    return p.stdout if raw else json.loads(p.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-paired-app-") as tmp:
    root = Path(tmp)
    lhs, rhs = examples / "pinned-workbench" / "app.json", here / "candidate.json"
    suite = here / "suite.json"
    b = [examples / "pinned-map" / n for n in ("lookup.pack.json", "mapper.pack.json")]
    c = [here / n for n in ("lookup.pack.json", "mapper.pack.json")]

    def pins(prefix, paths):
        return [v for p in paths for v in (prefix, p, digest(p))]

    left_lock, right_lock = root / "baseline.lock.json", root / "candidate.lock.json"
    left_lock.write_bytes(call("app-lock", lhs, *pins("--pinned-pack", b), raw=True))
    right_lock.write_bytes(call("app-lock", rhs, *pins("--pinned-pack", c), raw=True))
    left_sha, right_sha = digest(left_lock), digest(right_lock)
    assert left_sha != right_sha

    def paired(ls=left_sha, rs=right_sha, cases=suite, baseroute=lhs, rhs_packs=None):
        return ("compare-app-replay", cases, "--baseline", baseroute, left_lock, ls,
                "--candidate", rhs, right_lock, rs, *pins("--baseline-pack", b),
                *(pins("--candidate-pack", c) if rhs_packs is None else rhs_packs))

    for manifest, lock, pack_set in ((lhs, left_lock, b), (rhs, right_lock, c)):
        prior = call("replay-app", manifest, suite, "--lock", lock, *pins("--pinned-pack", pack_set))
        assert prior["cases"] == 6 and len(prior["mismatches"]) == 2 and prior["passed"] is False

    expected = {
        "schema": 1, "status": "compared", "suite_sha256": digest(suite),
        "baseline_lock_sha256": left_sha, "candidate_lock_sha256": right_sha,
        "cases": 6, "baseline_matches": 4, "candidate_matches": 4,
        "both_match": 3, "both_miss": 1, "regressions": 1, "improvements": 1,
        "status_disagreements": 0, "format_disagreements": 0, "body_disagreements": 3,
    }
    assert call(*paired()) == expected and call(*paired()) == expected
    call(*paired(rs="0" * 64), expected_error="conflict")
    call(*paired(rhs_packs=("--candidate-pack", c[0], "0" * 64)), expected_error="conflict")

    revised = root / "baseline-drift.json"
    revised.write_bytes(lhs.read_bytes() + b" ")
    call(*paired(baseroute=revised), expected_error="conflict")
    unknown = root / "bad-suite.json"
    o = json.loads(suite.read_bytes())
    o["cases"][0]["target"] = "https://example.invalid/api/check"
    unknown.write_text(json.dumps(o), encoding="utf-8")
    call(*paired(cases=unknown), expected_error="invalid_input")
    assert digest(left_lock) == left_sha and digest(right_lock) == right_sha

print("Paired app replay: both 4/6, 1 regression + 1 improvement, 3 body changes including a shared oracle miss; stale pins rejected.")
