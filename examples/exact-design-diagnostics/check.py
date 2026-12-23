"""Exact synthetic positive/refusal proofs for both native DSL forms."""
from itertools import permutations
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (without optimization): python3 check.py /trusted/atomloom")
native = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
inputs = json.loads((here / "input.json").read_bytes())
expected = json.loads((here / "expected.json").read_bytes())

def finish(order):
    a = b = 0
    for job in order:
        a += job["stage_a"]
        b = max(a,b) + job["stage_b"]
    return b

assert min(map(finish, permutations(inputs["jobs"]))) == int(expected["shop"]["makespan_decimal"])
with TemporaryDirectory() as directory:
    work = Path(directory)
    portable, data = work / "compiled.json", work / "inputs.json"
    source = here / "flow.loom"

    def call(*args, denied=False):
        p = subprocess.run([native,*args],cwd=work,stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout
        else:
            assert p.returncode == 0 and not p.stderr
        return p.stdout

    portable.write_bytes(call("compile-text",source))

    def both(values,denied=False):
        data.write_text(json.dumps(values),encoding="utf-8")
        a=call("run-text",source,"--input",data,denied=denied)
        b=call("run",portable,"--input",data,denied=denied)
        assert a==b
        return None if denied else json.loads(a)

    assert both(inputs) == expected
    assert both(dict(inputs, jobs=[], schedule=[[0,1],[1,0]])) == dict(expected,
        shop=dict(makespan_decimal="0",jobs=[]),latin=dict(order=2,balanced=True,rows=[],columns=[]))
    for key,value in dict(jobs=inputs["jobs"]+[dict(stage_a=0,stage_b=1)],serial_ticks=0,
        cases=inputs["cases"]+[dict(ensemble=[1],actual=0)],levels_basis_points=[0,0,1],
        runs=inputs["runs"]+[[0,0,1,2]],schedule=[[0,1],[1,2]]).items():
        both(dict(inputs,**{key:value}),denied=True)
    print("PASS exact design diagnostics: 2 exact positives and 6 whole refusals in both forms")
