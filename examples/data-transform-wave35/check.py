"""Independent synthetic uncertain-value bound composition and grouped ranking oracle."""
import argparse
from fractions import Fraction
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def wire(v):return dict(numerator=str(v.numerator),denominator=str(v.denominator))
def reconcile(d):
    out=[]
    for k in dict.fromkeys(x['key'] for x in d['rows']):
        xs=[r for r in d['rows'] if r['key']==k];lo=max(r['lower'] for r in xs);hi=min(r['upper'] for r in xs)
        out.append(dict(key=k,count=len(xs),status='consistent' if lo<=hi else 'conflict',intersection=dict(lower=lo,upper=hi) if lo<=hi else None,largest_lower=lo,smallest_upper=hi,envelope=dict(lower=min(r['lower'] for r in xs),upper=max(r['upper'] for r in xs))))
    return out
def classify(d):
    out=[]
    for i,r in enumerate(d['rows']):
        a,b=[sum(e<=r[k] for e in d['thresholds']) for k in ('lower','upper')]
        out.append(dict(ordinal=i,key=r['key'],first_bin=a,last_bin=b,definite=a==b))
    return out
def ranks(d):
    rows=d['rows'];out=[]
    for i,r in enumerate(rows):
        peers=[p for j,p in enumerate(rows) if p['key']==r['key'] and j!=i]
        possible=[1+sum(v>x for v in choices) for x in [r['lower'],r['upper']] for choices in itertools.product(*[[p['lower'],p['upper']] for p in peers])]
        out.append(dict(key=r['key'],ordinal=i,best_rank=min(possible),worst_rank=max(possible)))
    return out
def dominance(d):
    out=[]
    for i,a in enumerate(d['rows']):
        for j,b in enumerate(d['rows']):
            if i==j or a['key']!=b['key']:continue
            outcomes=[x>y for x in (a['lower'],a['upper']) for y in (b['lower'],b['upper'])]
            if any(outcomes):out.append(dict(key=a['key'],left_ordinal=i,right_ordinal=j,definite=all(outcomes)))
    return out
def product(d):
    out=[]
    for i,r in enumerate(d['pairs']):
        corners=[r[a]*r[b] for a in ('left_lower','left_upper') for b in ('right_lower','right_upper')]
        out.append(dict(ordinal=i,lower=str(min(corners)),upper=str(max(corners))))
    return out
def quotient(d):
    out=[]
    for i,r in enumerate(d['pairs']):
        corners=[Fraction(r[a],r[b]) for a in ('left_lower','left_upper') for b in ('right_lower','right_upper')]
        out.append(dict(ordinal=i,lower=wire(min(corners)),upper=wire(max(corners))))
    return out
OPS=[
 ('records.reconcile_numeric_bounds_by_key_int',{'rows':'records'},reconcile),
 ('records.classify_interval_thresholds_int',{'rows':'records','thresholds':'array'},classify),
 ('records.group_interval_rank_bounds_int',{'rows':'records'},ranks),
 ('records.group_interval_dominance_pairs_int',{'rows':'records'},dominance),
 ('records.multiply_interval_bounds_int',{'pairs':'records'},product),
 ('records.divide_interval_bounds_int',{'pairs':'records'},quotient)]
def cases(i,r):
    xs=[MIN,MAX,-4,-1,0,1,4]
    if i<4:
        rows=[]
        for j in range(r.randrange(9)):
            a,b=sorted(r.choices(xs,k=2));rows.append(dict(key=r.choice('abc'),lower=a,upper=b))
        return dict(rows=rows,thresholds=sorted(r.sample(xs,r.randrange(8)))) if i==1 else dict(rows=rows)
    pairs=[]
    for j in range(r.randrange(14)):
        a,b=sorted(r.choices(xs,k=2));ds=r.choice([xs[:1]+[-4,-1],[1,4,MAX]]) if i==5 else xs
        c,d=sorted(r.choices(ds,k=2));pairs.append(dict(left_lower=a,left_upper=b,right_lower=c,right_upper=d))
    return dict(pairs=pairs)
BAD=[dict(rows=[dict(key='a',lower=2,upper=1)]),dict(rows=[],thresholds=[1,1]),dict(rows=[dict(key='a',lower=False,upper=1)]),dict(rows=[dict(key='a',lower=0,upper=1,extra=1)]),dict(pairs=[dict(left_lower=3,left_upper=2,right_lower=1,right_upper=2)]),dict(pairs=[dict(left_lower=0,left_upper=1,right_lower=-1,right_upper=1)])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1538)
    with tempfile.TemporaryDirectory(prefix="wave35-proof-") as tmp:
        t=Path(tmp);src=t/"f.loom";canonical=t/"f.json";data=t/"input.json"
        for i,(name,ports,oracle) in enumerate(OPS):
            src.write_text("loom 1;\nformula proof;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+
                           f"let result = {name}@1.0.0("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput result=$steps.result;\n")
            compiled=call("compile-text",src);assert compiled.returncode==0,compiled.stderr;canonical.write_bytes(compiled.stdout)
            for j in range(26):
                d=BAD[i] if j==25 else cases(i,rng);data.write_text(json.dumps(d,separators=(",",":")))
                x=call("run-text",src,"--input",data);y=call("run",canonical,"--input",data)
                if j==25:assert x.returncode!=0 and y.returncode!=0 and not x.stdout and not y.stdout
                else:
                    assert x.returncode==y.returncode==0,(name,x.stderr,y.stderr)
                    assert x.stdout==y.stdout and json.loads(x.stdout)==dict(result=oracle(d)),name
            print(name,"PASS 25 exact/1 refusal both DSL")
if __name__=="__main__":main()
