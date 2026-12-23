"""Offline authored and portable checks with independent tiny reference oracles."""
from fractions import Fraction
from functools import lru_cache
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
want = json.loads((here / "expected.json").read_bytes())

@lru_cache(None)
def minimum(i, cached):
    if i == len(sample["accesses"]):
        return 0
    a = sample["accesses"][i]
    if a in cached:
        return minimum(i + 1, cached)
    if len(cached) < sample["cache_capacity"]:
        return 1 + minimum(i + 1, cached | {a})
    return 1 + min(minimum(i + 1, (cached - {x}) | {a}) for x in cached)

assert minimum(0, frozenset()) == want["offline"]["minimum_misses"]

def sse(values):
    mean = Fraction(sum(values), len(values))
    return sum((x - mean) ** 2 for x in values)

x = sample["samples"]
gain = sse(x) - min(sse(x[:i]) + sse(x[i:]) for i in range(1,len(x)))
assert gain == Fraction(int(want["split"]["sse_gain"]["numerator"]),
                        int(want["split"]["sse_gain"]["denominator"]))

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
    plateau = [dict(threshold=0,false_positive=3,false_negative=2),
               dict(threshold=1,false_positive=3,false_negative=2)]
    alternate = dict(sample, accesses=[], events=[], samples=[1,1,1], points=plateau)
    assert both(alternate) == dict(want, lru=[], offline=dict(accesses=0,minimum_misses=0), leases=[],
        split=dict(split=None,sse_gain=dict(numerator="0",denominator="1")),
        equal_error=dict(exact=dict(ordinal=0,threshold=0,error_rate=dict(numerator="1",denominator="2")),bracket=None,points=2))
    bad = dict(accesses=["valid",""], events=sample["events"]+[dict(kind="release",id="jobB")],
               strata=sample["strata"]+[dict(before_total=0,before_success=0,after_total=1,after_success=0)],
               samples=[0,False,1], points=sample["points"]+[dict(threshold=3,false_positive=1,false_negative=4)],
               cache_capacity=129)
    for k,v in bad.items():
        both(dict(sample, **{k:v}), refused=True)
    print("PASS exact ops attribution: 2 independent positives and 6 atomic refusals in both forms")
