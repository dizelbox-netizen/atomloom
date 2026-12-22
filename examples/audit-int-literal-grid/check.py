"""Independent stock CLI check of the checked-in synthetic two-axis grid."""
import hashlib
import itertools
import json
import re
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory


REQUEST = "e0ad61e28bf4ac5530baed68eb1b04b18c94d7e05376e2feedad312c7d720b30"
FORMULA = "32dcb092f147f4aac2abde78c08308fdf25d1d84a95c92cecb454728f4fb46be"
PLAN = "8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946"


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def unique(pairs):
    result = {}
    for name, value in pairs:
        assert name not in result, "duplicate response key"
        result[name] = value
    return result


def main(cli, example):
    request = (example / "request.json").read_bytes()
    formula = (example / "incumbent.loom").read_bytes()
    assert sha(request) == REQUEST and sha(formula) == FORMULA
    spec = json.loads(request)
    cases = [(2, 2), (1, 4), (4, 1)]
    oracle = [x >= 2 and y >= 2 for x, y in cases]
    assert [
        (c["input"]["x"], c["input"]["y"], c["expected"]["pass"])
        for c in spec["calibration"]
    ] == [(x, y, expected) for (x, y), expected in zip(cases, oracle)]

    def correctness(a, b):
        return [((x > a) and (y > b)) == e for (x, y), e in zip(cases, oracle)]

    baseline = correctness(-1, -1)

    with TemporaryDirectory(prefix="atomloom-grid-check-") as tmp:
        directory = Path(tmp)
        req = directory / "request.json"
        inc = directory / "incumbent.loom"

        def call(req_bytes, inc_bytes=formula, req_pin=None, inc_pin=FORMULA,
                 plan_pin=PLAN):
            req.write_bytes(req_bytes)
            inc.write_bytes(inc_bytes)
            return subprocess.run(
                [str(cli), "audit-int-literal-grid", str(req), str(inc),
                 "--expect-request", req_pin or sha(req_bytes),
                 "--expect-file", inc_pin, "--expect-incumbent", plan_pin],
                cwd=directory, env={"HOME": tmp, "PATH": "/usr/bin:/bin"},
                stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
            )

        def success(proc):
            assert proc.returncode == 0 and not proc.stderr, "unexpected CLI failure"
            assert proc.stdout.count(b"\n") == 1 and proc.stdout.endswith(b"\n")
            return json.loads(proc.stdout, object_pairs_hook=unique)

        report = success(call(request))
        assert set(report) == {
            "schema", "status", "incumbent_plan", "axes", "cases",
            "runs", "budget", "baseline", "trials",
        }
        assert report["schema"] == 1 and report["status"] == "int_literal_grid_audit"
        assert report["incumbent_plan"] == PLAN
        assert report["axes"] == spec["axes"]
        assert report["cases"] == 3 and report["runs"] == 15
        assert report["budget"] == {"max_runs": 15, "max_steps_per_run": 8}
        assert report["baseline"] == {"correct": sum(baseline), "failed": 0}

        values = list(itertools.product((-1, 1), repeat=2))
        assert len(report["trials"]) == len(values)
        for trial, (a, b) in zip(report["trials"], values):
            assert set(trial) == {
                "values", "plan_hash", "correct", "failed", "regressions", "improvements",
            }
            correct = correctness(a, b)
            assert trial["values"] == [a, b]
            assert re.fullmatch(r"[0-9a-f]{64}", trial["plan_hash"])
            assert trial["correct"] == sum(correct) and trial["failed"] == 0
            assert trial["regressions"] == sum(old and not new for old, new in zip(baseline, correct))
            assert trial["improvements"] == sum(not old and new for old, new in zip(baseline, correct))
        plans = [trial["plan_hash"] for trial in report["trials"]]
        assert plans[0] == PLAN and len(set(plans)) == 4

        def encoded(change):
            varied = json.loads(request)
            change(varied)
            return json.dumps(varied, ensure_ascii=False).encode("utf-8")

        unsorted = encoded(lambda v: [axis["values"].reverse() for axis in v["axes"]])
        assert success(call(unsorted)) == report
        rejected = [
            call(request + b"\n", req_pin=REQUEST),
            call(request, formula + b"\n"),
            call(request, plan_pin="0" * 64),
            call(encoded(lambda v: v.update(max_runs=14))),
            call(encoded(lambda v: v["axes"][0].update(values=[1, 1]))),
            call(encoded(lambda v: v["axes"][1].update(step="left"))),
            call(request.replace(b'"schema": 1', b'"schema": 1, "schema": 1', 1)),
        ]
        assert all(result.returncode != 0 and result.stdout == b"" for result in rejected)
    print("grid: baseline 1/3; trials 1/2/2/3; 15 runs; reversed axes normalize; 7 refusals")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: python3 -IB check.py ATOMLOOM EXAMPLE_DIR")
    main(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True))
