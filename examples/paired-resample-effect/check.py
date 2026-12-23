"""Independent Fraction oracle for explicit paired resampling."""
import argparse
from fractions import Fraction as F
import hashlib
import json
from pathlib import Path
import random
import statistics
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
MIN,MAX=-(1<<63),(1<<63)-1
def ratio(v):
    return dict(numerator=str(v.numerator),denominator=str(v.denominator))
def summary(values):
    values=list(map(F,values))
    return dict(count=len(values),right_greater=sum(v>0 for v in values),
                equal=sum(v==0 for v in values),right_less=sum(v<0 for v in values),
                mean_delta=ratio(statistics.mean(values)),median_delta=ratio(statistics.median(values)))
def oracle(data):
    values=[r["right"]-r["left"] for r in data["rows"]]
    return dict(effect=dict(original=summary(values),replicates=[
        dict(ordinal=i,summary=summary([values[j] for j in draw])) for i,draw in enumerate(data["draws"])]))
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
    with tempfile.TemporaryDirectory(prefix="paired-resample-proof-") as tmp:
        path=Path(tmp)/"input.json"
        def check(d,reject=False,raw=None):
            nonlocal good,bad
            path.write_text(raw if raw is not None else json.dumps(d,separators=(",",":")),encoding="utf-8")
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
        check(dict(rows=[dict(left=MIN,right=MAX)],draws=[[0],[0]]))
        opposite=[dict(left=MIN,right=MAX),dict(left=MAX,right=MIN)]
        check(dict(rows=opposite,draws=[[0,1],[1,0]]))
        check(dict(rows=opposite+[dict(left=7,right=7)],draws=[[0,1,2],[2,2,2]]))
        check(dict(rows=[dict(left=MIN,right=MIN),dict(left=MAX,right=MAX)],draws=[[0,1],[1,1]]))
        # Raw JSON index lexical checks; do not normalize exponent/fraction via Python.
        check(None,True,raw='{"rows":[{"left":0,"right":1}],"draws":[[0.0]]}')
        check(None,True,raw='{"rows":[{"left":0,"right":1}],"draws":[[0e0]]}')
        rng=random.Random(4318)
        for _ in range(35):
            n=rng.randrange(1,20)
            rows=[dict(left=rng.choice([MIN,MAX,-1,0,1,3]),right=rng.choice([MIN,MAX,-1,0,1,3])) for _ in range(n)]
            draws=[rng.choices(range(n),k=n) for _ in range(rng.randrange(1,8))]
            d=dict(rows=rows,draws=draws)
            check(d)
            perm=list(range(n));rng.shuffle(perm)
            inverse={old:new for new,old in enumerate(perm)}
            permuted=dict(rows=[rows[i] for i in perm],draws=[[inverse[j] for j in draw] for draw in draws])
            assert oracle(d)==oracle(permuted)
            check(permuted)
        goodrow=dict(left=0,right=1)
        check(dict(rows=[goodrow],draws=[[0]]*256))
        check(dict(rows=[goodrow],draws=[[0]]*257),True)
        check(dict(rows=[goodrow]*1025,draws=[[0]*1025]),True)
        # Direct Go tests additionally cover exact total index cap and +1 draw.
        for row in (None,True,{"left":0},{"left":0,"right":1,"extra":0},{"left":"0","right":1}):
            check(dict(rows=[row],draws=[[0]]),True)
        for draw in (None,True,[],[0,0],[-1],[1],["0"],[True]):
            check(dict(rows=[goodrow],draws=[[0],draw]),True)
        check(dict(rows=[],draws=[[0]]),True)
        check(dict(rows=[goodrow],draws=[]),True)
    print(f"PASS {good} exact and {bad} refusals, both native DSL forms")
if __name__=="__main__":
    main()
