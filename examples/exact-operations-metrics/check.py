"""Offline exact native parity against a hand oracle for both DSL forms."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (no optimization): python3 check.py /trusted/atomloom")
binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sample = json.loads((here / "input.json").read_bytes())
expected = json.loads((here / "expected.json").read_bytes())
with TemporaryDirectory() as path:
    root = Path(path)
    portable, data = root / "compiled.json", root / "input.json"

    def call(*args, refused=False):
        p = subprocess.run([binary, *args], cwd=root, timeout=15, stdin=subprocess.DEVNULL, capture_output=True)
        if refused:
            assert p.returncode == 1 and not p.stdout, "expected refusal without partial output"
        else:
            assert p.returncode == 0 and not p.stderr, "native command failed"
        return p.stdout

    flow = here / "flow.loom"
    portable.write_bytes(call("compile-text", flow))

    def both(value, refused=False):
        data.write_text(json.dumps(value), encoding="utf-8")
        a = call("run-text", flow, "--input", data, refused=refused)
        b = call("run", portable, "--input", data, refused=refused)
        assert a == b
        return None if refused else json.loads(a)

    assert both(sample) == expected
    hi, lo = 2**63 - 1, -(2**63)
    extremes = dict(sample, intervals=[dict(start=lo,end=hi,units=hi)] * 2,
                    target_basis_points=10000)
    changed = dict(expected, concurrency=[dict(active_jobs=2, active_units_decimal=str(2*hi),
                   duration_ticks_decimal=str(hi-lo), unit_ticks_decimal=str(2*hi*(hi-lo)))],
                   budget=dict(allowed_failures=dict(numerator="0",denominator="1"),
                               remaining_failures=dict(numerator="-2",denominator="1"),
                               burn_ratio=None,budget_exceeded=True))
    assert both(extremes) == changed
    assert both(dict(sample, intervals=[])) == dict(expected, concurrency=[])
    assert both(dict(sample, intervals=list(reversed(sample["intervals"])))) == expected
    bad = dict(failed=16, samples=[0,True], buckets=sample["buckets"]+[dict(lower=20,upper=30,count=1)],
               intervals=sample["intervals"]+[dict(start=2,end=3,units=0)], attempts=[1,0],
               rows=sample["rows"]+[dict(deadline=0,finished=4)])
    for key, value in bad.items():
        both(dict(sample, **{key:value}), refused=True)
    print("PASS exact operations metrics: 4 independent positives and 6 atomic refusals in both forms")
