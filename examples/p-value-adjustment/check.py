"""Independent exact Fraction oracle using explicit rank prefix/suffix sets."""
import argparse
from fractions import Fraction as F
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
def ratio(v):
    return dict(numerator=str(v.numerator),denominator=str(v.denominator))
def oracle(rows):
    p=[F(int(row["numerator"]),int(row["denominator"])) for row in rows]
    ordered=sorted(p)
    m=len(p)
    out=[]
    for ordinal,v in enumerate(p):
        h=min(F(1),max((m-i)*x for i,x in enumerate(ordered) if x<=v))
        b=min([F(1)]+[m*x/(i+1) for i,x in enumerate(ordered) if x>=v])
        out.append(dict(ordinal=ordinal,p=ratio(v),holm=ratio(h),benjamini_hochberg=ratio(b)))
    return dict(adjusted=out)
def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument("cli",type=Path)
    ap.add_argument("--expected-cli-sha256",required=True)
    args=ap.parse_args()
    cli=args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256
    def call(*argv):
        return subprocess.run([str(cli),*map(str,argv)],capture_output=True,timeout=20)
    compiled=call("compile-text",HERE/"flow.loom")
    assert compiled.returncode==0 and not compiled.stderr
    assert json.loads(compiled.stdout)==json.loads((HERE/"flow.loom.json").read_bytes())
    fixture=json.loads((HERE/"input.json").read_bytes())["rows"]
    assert oracle(fixture)==json.loads((HERE/"expected.json").read_bytes())
    good,bad=0,0
    with tempfile.TemporaryDirectory(prefix="p-adjust-proof-") as tmp:
        path=Path(tmp)/"input.json"
        def check(rows,reject=False):
            nonlocal good,bad
            path.write_text(json.dumps(dict(rows=rows),separators=(",",":")),encoding="utf-8")
            a=call("run-text",HERE/"flow.loom","--input",path)
            b=call("run",HERE/"flow.loom.json","--input",path)
            if reject:
                assert a.returncode!=0 and b.returncode!=0 and not a.stdout and not b.stdout
                assert a.stderr==b.stderr
                bad+=1
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr
                assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(rows)
                ordered=sorted(json.loads(a.stdout)["adjusted"],key=lambda r:F(int(r["p"]["numerator"]),int(r["p"]["denominator"])))
                for method in ("holm","benjamini_hochberg"):
                    vals=[F(int(r[method]["numerator"]),int(r[method]["denominator"])) for r in ordered]
                    assert vals==sorted(vals)
                good+=1
        check(fixture)
        check(list(reversed(fixture)))
        check([ratio(F(1,1<<1023)),ratio(F(1,10**320-1)),ratio(F(0)),ratio(F(1))])
        rng=random.Random(7859)
        for _ in range(40):
            rows=[ratio(F(rng.randrange(101),100)) for _ in range(rng.randrange(1,18))]
            check(rows)
            rng.shuffle(rows)
            check(rows)
        for row in (None,True,"x",{"numerator":"01","denominator":"1"},
                    {"numerator":"-1","denominator":"3"},{"numerator":"+1","denominator":"3"},
                    {"numerator":"1","denominator":"0"},{"numerator":"2","denominator":"1"},
                    {"numerator":"1","denominator":"9"*321},{"numerator":1,"denominator":"2"},
                    {"numerator":"1"},{"numerator":"1","denominator":"2","extra":0},
                    {"numerator":"１","denominator":"2"}):
            check([ratio(F(0)),row],True)
        check([],True)
    print(f"PASS {good} exact and {bad} refusals, both native DSL forms")
if __name__=="__main__":
    main()
