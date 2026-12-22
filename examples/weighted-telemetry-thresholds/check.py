"""Check exact weighted threshold counts against an independent integer scan."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"
MIN, MAX = -(1 << 63), (1 << 63) - 1
sample = {
    "baseline": [{"value": v, "weight": w} for v, w in [(4, 1), (-2, 2), (MIN, 1), (-2, 3), (MAX, 4), (0, 0)]],
    "observed": [{"value": v, "weight": w} for v, w in [(0, 3), (MAX, 1), (-2, 2), (MIN, 6)]],
    "thresholds": [MAX, -2, 0, MIN, -2],
}


def oracle(samples, thresholds):
    return [{
        "query": q,
        "below": sum(row["weight"] for row in samples if row["value"] < q),
        "equal": sum(row["weight"] for row in samples if row["value"] == q),
        "above": sum(row["weight"] for row in samples if row["value"] > q),
        "total": sum(row["weight"] for row in samples),
    } for q in thresholds]


expected = {key: oracle(sample[key], sample["thresholds"]) for key in ("baseline", "observed")}
assert expected["baseline"][1] == {"query": -2, "below": 1, "equal": 5, "above": 5, "total": 11}
assert expected["observed"][2] == {"query": 0, "below": 8, "equal": 3, "above": 1, "total": 12}

with TemporaryDirectory(prefix="atomloom-telemetry-thresholds-") as work:
    root = Path(work)
    portable, inputs = root / "flow.json", root / "inputs.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
    commands = ([binary, "run-text", source, "--input", inputs], [binary, "run", portable, "--input", inputs])

    def verify(input_value, want=None):
        inputs.write_text(json.dumps(input_value), encoding="utf-8")
        runs = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in commands]
        if want is None:
            assert all(run.returncode == 1 and not run.stdout for run in runs), runs
            assert all(json.loads(run.stderr)["node"] == "observed_mass" for run in runs), runs
        else:
            assert all(run.returncode == 0 and not run.stderr for run in runs), runs
            assert runs[0].stdout == runs[1].stdout
            assert json.loads(runs[0].stdout) == want

    verify(sample, expected)
    verify(dict(sample, observed=[{"value": 2, "weight": MAX}, {"value": 3, "weight": 1}]))
    verify(dict(sample, observed=[{"value": 2, "weight": 0}]))

print("Two telemetry cohorts: exact signed thresholds, repeats, tie weight and fail-closed overflow.")
