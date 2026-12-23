"""Independent synthetic oracle for six relation and rule transformations."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'))
def score(d):
    return [dict(ordinal=i,model=m['name'],score=str(m['intercept']+sum(r[t['field']]*t['coefficient'] for t in m['terms']))) for i,r in enumerate(d['rows']) for m in d['models']]
def neighbors(d):
    out=[]
    for i,x in enumerate(d['left']):
        ds=sorted((sum((x[f['field']]-y[f['field']])**2*f['weight'] for f in d['fields']),j) for j,y in enumerate(d['right']))
        out.extend(dict(left_ordinal=i,right_ordinal=j,rank=rank,distance_squared=str(s)) for rank,(s,j) in enumerate(ds[:d['limit']]))
    return out
def fit(d):
    from collections import Counter
    counts=Counter(r[d['field']] for r in d['rows'])
    return dict(total=len(d['rows']),bins=[dict(value=v,count=n) for v,n in sorted(counts.items())])
def apply(d):
    bins=d['reference']['bins'];out=[]
    for i,r in enumerate(d['rows']):
        v=r[d['field']]
        out.append(dict(ordinal=i,less=sum(b['count'] for b in bins if b['value']<v),equal=sum(b['count'] for b in bins if b['value']==v),total=d['reference']['total']))
    return out
def paired(d):
    out=[]
    for p in d['pairs']:
        l,rr=p['left_field'],p['right_field'];samples=[dict(ordinal=i,left=r[l],right=r[rr]) for i,r in enumerate(d['rows']) if r.get(l) is not None and r.get(rr) is not None]
        out.append(dict(p,samples=samples,excluded_count=len(d['rows'])-len(samples)))
    return out
def moments(d):
    rows=d['rows'];out=[]
    for k in dict.fromkeys(r['key'] for r in rows):
        xs=[(r['left'],r['right']) for r in rows if r['key']==k]
        out.append(dict(key=k,count=len(xs),sum_left=str(sum(x for x,y in xs)),sum_right=str(sum(y for x,y in xs)),sum_left_squares=str(sum(x*x for x,y in xs)),sum_right_squares=str(sum(y*y for x,y in xs)),sum_cross=str(sum(x*y for x,y in xs))))
    return out
OPS=[
 ('records.score_explicit_linear_models_int',{'rows':'records','models':'records'},score),
 ('records.match_weighted_numeric_neighbors_int',{'left':'records','right':'records','fields':'records','limit':'int64'},neighbors),
 ('records.fit_empirical_cdf_table_int',{'rows':'records','field':'string'},fit),
 ('records.apply_empirical_cdf_table_int',{'rows':'records','field':'string','reference':'object'},apply),
 ('records.materialize_pairwise_complete_samples_int',{'rows':'records','pairs':'records'},paired),
 ('records.build_group_cross_moment_states_int',{'rows':'records'},moments)]
def cases(i,r):
    vals=[MIN,MAX,-1,0,1]
    def rs():return [dict(x=r.choice(vals),y=r.choice(vals)) for _ in range(r.randrange(9))]
    if i==0:return dict(rows=rs(),models=[dict(name=f'm{j}',intercept=r.choice(vals),terms=[dict(field=f,coefficient=r.choice(vals)) for f in 'xy']) for j in range(3)])
    if i==1:return dict(left=rs(),right=rs(),fields=[dict(field=f,weight=r.choice([1,2,MAX])) for f in 'xy'],limit=r.randrange(1,6))
    if i==2:return dict(rows=[dict(x=r.choice(vals)) for _ in range(r.randrange(1,12))],field='x')
    if i==3:return dict(rows=rs(),field='x',reference=fit(dict(rows=[dict(x=r.choice(vals)) for _ in range(r.randrange(1,12))],field='x')))
    if i==4:return dict(rows=[{f:r.choice(vals+[None]) for f in 'xyz' if r.randrange(2)} for _ in range(15)],pairs=[dict(left_field='x',right_field='y'),dict(left_field='z',right_field='x')])
    return dict(rows=[dict(key=r.choice('abc'),left=r.choice(vals),right=r.choice(vals)) for _ in range(r.randrange(20))])
BAD=[
 dict(rows=[],models=[]),
 dict(left=[],right=[],fields=[dict(field='x',weight=0)],limit=1),
 dict(rows=[],field='x'),
 dict(rows=[],field='x',reference=dict(total=2,bins=[dict(value=0,count=1)])),
 dict(rows=[dict(x=None,y=True)],pairs=[dict(left_field='x',right_field='y')]),
 dict(rows=[dict(key='a',left=None,right=1)])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1208)
    with tempfile.TemporaryDirectory(prefix="wave25-proof-") as tmp:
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
