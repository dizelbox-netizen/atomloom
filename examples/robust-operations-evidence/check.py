"""Synthetic independent checks of both native DSL forms."""
from itertools import permutations, product
from fractions import Fraction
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
want = json.loads((here / "expected.json").read_bytes())
left = [r["position"] for r in sample["circle"] for _ in range(r["left"])]
right = [r["position"] for r in sample["circle"] for _ in range(r["right"])]
period = sample["period"]
assert min(sum(min(abs(a-b),period-abs(a-b)) for a,b in zip(left, perm)) for perm in permutations(right)) == int(want["transport"]["transport_cost_decimal"])
choices = [[(0, 1) if pair[k] is None else (int(pair[k]),) for k in ("left","right")] for pair in sample["pairs"]]
differences = [Fraction(sum(b-a for a,b in zip(out[::2],out[1::2])),len(choices))
               for out in product(*(c for pair in choices for c in pair))]
for name,value in [("minimum_difference",min(differences)),("maximum_difference",max(differences))]:
    assert want["contrast"][name] == dict(numerator=str(value.numerator),denominator=str(value.denominator))
with TemporaryDirectory() as path:
    root = Path(path)
    portable, data = root / "compiled.json", root / "input.json"

    def call(*args, refused=False):
        p = subprocess.run([binary, *args], cwd=root, timeout=15, stdin=subprocess.DEVNULL,capture_output=True)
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
    empty_pending = dict(sample, weights=[0], sets=[], counter_rows=[], samples=[])
    assert both(empty_pending) == dict(want, support=dict(nonzero=0,weight_total_decimal="0",
                                         effective_size=None,largest_weight_share=None),failure_sets=[],wrap=[],clock=[])
    bad = dict(circle=sample["circle"]+[dict(position=10,left=0,right=0)],weights=[1,-1],
               pairs=sample["pairs"]+[dict(left=0,right=True)],sets=[[1,1]],max_increment="3",
               samples=sample["samples"]+[dict(local=5,reference=1)])
    for k,v in bad.items():
        both(dict(sample, **{k:v}), refused=True)
    print("PASS robust operations: 2 exact positives and 6 atomic refusals in both forms")
