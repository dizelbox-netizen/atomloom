from pathlib import Path
from collections import Counter
from fractions import Fraction
from itertools import combinations, product
import json
import subprocess
import sys
import tempfile

D = Path(__file__).resolve().parent
LOW, HIGH = -(2**63), 2**63-1

def row(l,r):
    return {"left":l,"right":r}

def oracle(rows):
    def sign(x):
        return (x>0)-(x<0)
    signs = Counter((sign(a["left"]-b["left"]), sign(a["right"]-b["right"]))
                    for a,b in combinations(rows,2))
    concordant = signs[1,1]+signs[-1,-1]
    discordant = signs[1,-1]+signs[-1,1]
    comparable = concordant+discordant
    f = Fraction(concordant-discordant,comparable) if comparable else None
    return {"agreement":{"row_count":len(rows),"pair_count":sum(signs.values()),
            "concordant":concordant,"discordant":discordant,
            "left_tie_only":signs[0,1]+signs[0,-1],
            "right_tie_only":signs[1,0]+signs[-1,0],"both_tied":signs[0,0],
            "comparable_agreement":None if f is None else
                {"numerator":f.numerator,"denominator":f.denominator}}}

def main():
    flow, sample = (D/"flow.loom"), (D/"input.json")
    fixture = json.loads(sample.read_bytes())["rows"]
    assert oracle(fixture) == json.loads((D/"expected.json").read_bytes())
    ws = json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode() == flow.read_bytes() and ws["inputs"].encode() == sample.read_bytes()
    if sys.argv[1:]==["--oracle-only"]:
        for x in product((LOW,0,HIGH),repeat=6):
            rs = [row(x[i],x[i+1]) for i in (0,2,4)]
            out = oracle(rs)
            assert out == oracle(rs[::-1])
            a = out["agreement"]
            assert sum(a[k] for k in ("concordant","discordant","left_tie_only","right_tie_only","both_tied"))==3
        print("Handwritten golden and permutation/pair invariants on 729 exact synthetic tables verified.")
        return

    binary = Path(sys.argv[1])
    assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)

    with tempfile.TemporaryDirectory() as temp:
        portable, inp = Path(temp)/"flow.json", Path(temp)/"input.json"
        p = cli("compile-text",flow)
        assert p.returncode == 0 and p.stdout, p.stderr
        portable.write_bytes(p.stdout)
        def run(rows, denied=False):
            inp.write_text(json.dumps({"rows": rows}))
            a = cli("run-text",flow,"--input",inp)
            b = cli("run",portable,"--input",inp)
            if denied:
                assert a.returncode == b.returncode == 1 and not a.stdout and not b.stdout
            else:
                assert a.returncode == b.returncode == 0, (a.stderr,b.stderr)
                assert a.stdout == b.stdout and json.loads(a.stdout) == oracle(rows)

        dense = [row(i,-i) for i in range(512)]
        for rs in (fixture,fixture[::-1],[],[row(0,0)],
                   [row(7,0),row(7,HIGH)],[row(LOW,LOW),row(HIGH,HIGH)],
                   [row(0,0),row(1,2),row(0,3)],dense):
            run(rs)
        for tail in (row("0",1),row(False,1),row(0,None),{"left":0},
                     {"left":0,"right":1,"extra":False},row(HIGH+1,0)):
            run(fixture+[tail],True)
        run(dense+[row(512,-512)],True)
    print("Paired order: 8 exact positives and 7 no-output refusals, text and portable.")

if __name__ == "__main__":
    main()
