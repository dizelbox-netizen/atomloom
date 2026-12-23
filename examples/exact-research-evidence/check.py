"""Offline synthetic exact parity and refusal checks for both native DSL forms."""
from fractions import Fraction
from itertools import product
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
choices = [sorted({b-a for a in range(p["left_lower"],p["left_upper"]+1)
                     for b in range(p["right_lower"],p["right_upper"]+1)}) for p in sample["pairs"]]
medians = [Fraction(sum(pair),2) for pair in product(*choices)]
assert (min(medians),max(medians)) == tuple(Fraction(int(want["median"][k]["numerator"]),
                                                        int(want["median"][k]["denominator"]))
                                           for k in ("minimum_median","maximum_median"))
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
    alternate = dict(sample,influence=[dict(value=-3,weight=1)], votes=[])
    assert both(alternate) == dict(want,influence=dict(baseline_mean=dict(numerator="-3",denominator="1"),
           deletions=[dict(ordinal=0,remainder_weight_decimal="0",mean=None,minus_baseline=None)]),
           consensus=dict(winner=None,tied=False,deletions=[]))
    bad = dict(influence=sample["influence"]+[dict(value=0,weight=-1)],
               replicates=sample["replicates"]+[dict(samples=[])],
               strata=sample["strata"]+[dict(target_weight=1,total=1,success=None)],
               cells=sample["cells"]+[dict(row=0,column=0,count=0)],
               pairs=sample["pairs"]+[dict(left_lower=2,left_upper=1,right_lower=0,right_upper=1)],
               votes=sample["votes"]+[True])
    for k,v in bad.items():
        both(dict(sample, **{k:v}), refused=True)
    print("PASS exact research evidence: 2 independent positives and 6 atomic refusals in both forms")
