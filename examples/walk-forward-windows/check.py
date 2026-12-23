"""Independent Python wide integer direct-index oracle for complete folds."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
MIN,MAX=-(1<<63),(1<<63)-1
def oracle(d):
    rows=[]
    for i in range(2049):
        a=d["start"] if d["expanding"] else d["start"]+i*d["step"]
        b=d["start"]+i*d["step"]+d["train_width"]
        c=b+d["gap"]
        e=c+d["validation_width"]
        if e>d["end"]:
            return dict(folds=rows)
        if i==2048:
            raise ValueError("cap")
        rows.append(dict(fold=i,train_start=a,train_end=b,validation_start=c,validation_end=e))
    raise AssertionError("unreachable")
def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args()
    cli=args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256
    def call(*argv):
        return subprocess.run([str(cli),*map(str,argv)],capture_output=True,timeout=20)
    compiled=call("compile-text",HERE/"flow.loom")
    assert compiled.returncode==0 and not compiled.stderr
    assert json.loads(compiled.stdout)==json.loads((HERE/"flow.loom.json").read_bytes())
    fixture=json.loads((HERE/"input.json").read_bytes())
    assert oracle(fixture)==json.loads((HERE/"expected.json").read_bytes())
    good=bad=0
    with tempfile.TemporaryDirectory(prefix="walk-forward-proof-") as tmp:
        path=Path(tmp)/"input.json"
        def check(d,reject=False):
            nonlocal good,bad
            path.write_text(json.dumps(d,separators=(",",":")),encoding="utf-8")
            a=call("run-text",HERE/"flow.loom","--input",path)
            b=call("run",HERE/"flow.loom.json","--input",path)
            if reject:
                assert a.returncode!=0 and b.returncode!=0 and not a.stdout and not b.stdout
                assert a.stderr==b.stderr
                bad+=1
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr
                assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(d)
                good+=1
        check(fixture)
        check(dict(fixture,expanding=True))
        check(dict(fixture,end=6))
        check(dict(fixture,end=7))
        check(dict(fixture,end=8))
        check(dict(fixture,start=MIN,end=MAX,train_width=MAX,validation_width=MAX,step=MAX,gap=1))
        check(dict(fixture,start=MAX-1,end=MAX,train_width=MAX,validation_width=MAX,step=MAX,gap=MAX))
        check(dict(fixture,start=MIN,end=MAX,train_width=1,validation_width=1,step=1,gap=0),True)
        check(dict(fixture,start=0,end=2049,train_width=1,validation_width=1,step=1,gap=0))
        check(dict(fixture,start=0,end=2050,train_width=1,validation_width=1,step=1,gap=0),True)
        rng=random.Random(3814)
        for _ in range(40):
            start=rng.choice([MIN,MAX-1000,-500,0,57])
            end=start+rng.randrange(1,1000)
            va=rng.randrange(1,70)
            d=dict(start=start,end=end,train_width=rng.randrange(1,100),
                   validation_width=va,step=va+rng.randrange(0,80),gap=rng.randrange(0,60),expanding=False)
            check(d)
            check(dict(d,expanding=True))
        for d in (dict(fixture,end=0),dict(fixture,start=12),dict(fixture,train_width=0),
                  dict(fixture,train_width=-1),dict(fixture,validation_width=0),
                  dict(fixture,step=1),dict(fixture,gap=-1),dict(fixture,gap=True),
                  dict(fixture,expanding=1),dict(fixture,start=MIN-1),dict(fixture,end=MAX+1)):
            check(d,True)
    print(f"PASS {good} exact and {bad} refusals, both native DSL forms")
if __name__=="__main__":
    main()
