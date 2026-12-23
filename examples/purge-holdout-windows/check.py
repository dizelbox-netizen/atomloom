"""Independent exact interval purge oracle, both stock DSL forms."""
import argparse
import hashlib
import json
import random
import subprocess
import tempfile
from pathlib import Path

p=argparse.ArgumentParser(description=__doc__)
p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
a=p.parse_args();cli=a.cli.resolve(strict=True)
assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
here=Path(__file__).resolve().parent
def oracle(data):
    kept=[];excluded=[]
    for i,c in enumerate(data["candidates"]):
        hits=[j for j,h in enumerate(data["holdout"]) if max(c["start"],h["start"])<min(c["end"],h["end"])]
        if hits:excluded.append(dict(row=c,candidate_ordinal=i,first_holdout_ordinal=hits[0],overlap_count=len(hits)))
        else:kept.append(c)
    return dict(kept=kept,excluded=excluded)
with tempfile.TemporaryDirectory() as tmp:
    path=Path(tmp)/"input.json"
    def test(data,reject=False):
        path.write_text(json.dumps(data))
        calls=[subprocess.run([cli,cmd,here/f,"--input",path],capture_output=True,timeout=20) for cmd,f in [("run-text","flow.loom"),("run","flow.loom.json")]]
        if reject:assert all(r.returncode and not r.stdout for r in calls),calls
        else:assert all(not r.returncode and not r.stderr for r in calls) and calls[0].stdout==calls[1].stdout and json.loads(calls[0].stdout)==oracle(data),calls
    inp=json.loads((here/"input.json").read_bytes())
    assert oracle(inp)==json.loads((here/"expected.json").read_bytes())
    test(inp)
    rng=random.Random(880445)
    endpoints=[-(1<<63),-10,-1,0,1,10,(1<<63)-1]
    for _ in range(40):
        def table(n):
            rows=[]
            for i in range(n):
                s,e=sorted(rng.sample(endpoints,2));rows.append(dict(start=s,end=e,v=rng.randrange(3)))
            return rows
        d=dict(candidates=table(rng.randrange(30)),holdout=table(rng.randrange(30)))
        test(d)
    nested=dict(start=0,end=1,extra={"max":(1<<63)-1,"text":"a\x00\n\"β","array":[None,True,-(1<<63),{"k":"v"}]})
    test(dict(candidates=[dict(start=-(1<<63),end=-(1<<63)+1),nested,dict(start=(1<<63)-2,end=(1<<63)-1),nested],
              holdout=[dict(start=0,end=1),dict(start=0,end=1),dict(start=-(1<<63)+1,end=-(1<<63)+2),dict(start=(1<<63)-3,end=(1<<63)-2)]))
    # Raw fractional/exponent spellings are refused rather than coerced.
    for token in ("0.0","0e0","1.5","1e0"):
        for key,raw in [("candidates",'{"candidates":[{"start":'+token+',"end":2}],"holdout":[]}'),
                        ("holdout",'{"candidates":[],"holdout":[{"start":'+token+',"end":2}]}')]:
            path.write_text(raw)
            for cmd,f in [("run-text","flow.loom"),("run","flow.loom.json")]:
                r=subprocess.run([cli,cmd,here/f,"--input",path],capture_output=True,timeout=20)
                assert r.returncode and not r.stdout,(key,token,r)
    good=dict(start=0,end=1)
    for bad in ({},dict(start=0),dict(start=None,end=1),dict(start="0",end=1),dict(start=True,end=1),dict(start=0,end=0),dict(start=1,end=0)):
        test(dict(candidates=[good,bad],holdout=[good]),True)
        test(dict(candidates=[],holdout=[good,bad]),True)
print("PASS independent exact half-open purge oracle: 42 exact inputs, 22 refusals, both DSL forms")
