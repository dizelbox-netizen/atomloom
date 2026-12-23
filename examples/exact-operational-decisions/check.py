"""Independent native authored and portable checks on synthetic decisions."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from fractions import Fraction

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (no optimization): python3 check.py /trusted/atomloom")
binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sample = json.loads((here / "input.json").read_bytes())
want = json.loads((here / "expected.json").read_bytes())
shares = [Fraction(r["work"], r["capacity"]) for r in sample["workers"]]
fair = sum(shares)**2 / (len(shares) * sum(q*q for q in shares))
assert want["balance"]["balance"] == dict(numerator=str(fair.numerator), denominator=str(fair.denominator))
with TemporaryDirectory() as path:
    root = Path(path)
    portable, data = root / "compiled.json", root / "input.json"

    def call(*args, refused=False):
        p = subprocess.run([binary, *args], cwd=root, timeout=15,
                           stdin=subprocess.DEVNULL,capture_output=True)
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

    assert both(sample) == want
    alternate = dict(sample, jobs=[], rates=[], workers=[dict(work=0,capacity=1)], coarse=[], fine=[])
    assert both(alternate) == dict(want, priority=[], violation=dict(found=False, range=None),
                                   balance=dict(workers=1, nonzero_workers=0, balance=None), refinement=[])
    invalid = dict(latency=sample["latency"]+[dict(elapsed=0,completed=1)],jobs=sample["jobs"]+[dict(arrival=0,duration=0,priority=1)],
                   rates=sample["rates"]+[dict(total=1,failed=2)],cohort=sample["cohort"]+[dict(observed_through=1,active_ages=[1,1])],
                   workers=sample["workers"]+[dict(work=0,capacity=0)],fine=[dict(lower=-2,upper=-1,count=1),dict(lower=1,upper=1,count=2)])
    for k,v in invalid.items():
        both(dict(sample, **{k:v}), refused=True)
    print("PASS operational decisions: 2 exact positives and 6 atomic refusals in both forms")
