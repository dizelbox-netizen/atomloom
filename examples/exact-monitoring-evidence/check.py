"""Offline authored/portable native parity on independently specified goldens."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (without optimization): python3 check.py /trusted/atomloom")
binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sample = json.loads((here / "input.json").read_bytes())
oracle = json.loads((here / "expected.json").read_bytes())
with TemporaryDirectory() as path:
    root = Path(path)
    portable, data = root / "compiled.json", root / "input.json"

    def call(*args, refused=False):
        p = subprocess.run([binary, *args], cwd=root, timeout=15, stdin=subprocess.DEVNULL, capture_output=True)
        if refused:
            assert p.returncode == 1 and not p.stdout
        else:
            assert p.returncode == 0 and not p.stderr
        return p.stdout

    flow = here / "flow.loom"
    portable.write_bytes(call("compile-text", flow))

    def both(value, refused=False):
        data.write_text(json.dumps(value), encoding="utf-8")
        a = call("run-text", flow, "--input", data, refused=refused)
        b = call("run", portable, "--input", data, refused=refused)
        assert a == b
        return None if refused else json.loads(a)

    assert both(sample) == oracle
    empty = dict(sample, buckets=[], partitions=[], reported_total=0, reported_failed=0)
    assert both(empty) == dict(oracle,
        bounds=dict(minimum_at_or_below_decimal="0",maximum_at_or_below_decimal="0",total_decimal="0",exact=True),
        sli=dict(sum_total_decimal="0",sum_failed_decimal="0",partition_minus_reported_total_decimal="0",
                 partition_minus_reported_failed_decimal="0",reconciles=True,weighted_success=None))
    bad = dict(snapshots=[dict(upper=0,before=0,after=3),dict(upper=1,before=4,after=5)],
               buckets=sample["buckets"]+[dict(lower=10,upper=11,count=1)],
               stock=sample["stock"]+[dict(opening=1,arrivals=0,departures=-1,closing=0)],
               schedule=sample["schedule"]+[dict(at=0,cost=1)],
               partitions=sample["partitions"]+[dict(total=1,failed=2)],ticks=[0,2,1])
    for key, val in bad.items():
        both(dict(sample, **{key:val}), refused=True)
    print("PASS exact monitoring: 2 independent positives and 6 atomic refusals in both forms")
