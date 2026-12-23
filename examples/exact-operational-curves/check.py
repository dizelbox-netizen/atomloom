"""Synthetic independent exact audit of both native authored and portable DSL."""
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
for row in want["envelope"]:
    n = row["length_slots"]
    v, i = min((sum(sample["service"][i:i+n]), i) for i in range(len(sample["service"])-n+1))
    assert (str(v), i) == (row["minimum_service_decimal"], row["first_start_ordinal"])
for row in want["incidence"]:
    assert sum(Fraction(int(row[k]["numerator"]),int(row[k]["denominator"]))
               for k in ("incidence_a","incidence_b","event_free")) == 1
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

    assert both(sample) == want
    alternate = dict(sample, observations=[], service=[], queue_rows=[dict(arrivals=1,service_capacity=2)],
                     bounds=[dict(lower=-1,upper=0),dict(lower=0,upper=1)], transit_rows=[])
    assert both(alternate) == dict(want, incidence=[], envelope=[], transit=[], queue=[dict(ordinal=0,served=1,unused_capacity=1,backlog_decimal="0")],
        mean=dict(observations=2,unbounded_upper_rows=0,minimum_mean=dict(numerator="-1",denominator="2"),maximum_mean=dict(numerator="1",denominator="2")))
    bad = dict(service=[1,-1],queue_rows=sample["queue_rows"]+[dict(arrivals=0,service_capacity=-1)],
               bounds=sample["bounds"]+[dict(lower=2,upper=1)],
               transit_rows=sample["transit_rows"]+[dict(sender_tick=0,receiver_tick=0)],
               loads=[0,0],observations=sample["observations"]+[dict(tick=1,outcome="other")])
    for k,v in bad.items():
        both(dict(sample, **{k:v}), refused=True)
    print("PASS exact operational curves: 2 independent positives and 6 atomic refusals in both forms")
