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
def scores(d):return {(r['case'],r['variant']):r['score'] for r in d['rows']}
def grid(d):
    m=scores(d)
    return [dict(case=c,variant=v,present=(c,v) in m,score=m.get((c,v))) for c in d['cases'] for v in d['variants']]
def pair(d):
    m=scores(d);return [dict(case=c,left=m[c,d['left']],right=m[c,d['right']]) for c in d['cases']]
def wins(d):
    from itertools import combinations
    m=scores(d);out=[]
    for a,b in combinations(d['variants'],2):
        common=[(m[c,a],m[c,b]) for c in d['cases'] if (c,a) in m and (c,b) in m]
        w=sum(x!=y and (x>y)==d['higher_is_better'] for x,y in common);t=sum(x==y for x,y in common)
        out.append(dict(left_variant=a,right_variant=b,wins=w,ties=t,losses=len(common)-w-t,missing=len(d['cases'])-len(common)))
    return out
def regret(d):
    m=scores(d);out=[]
    for c in d['cases']:
        vals=[m[c,v] for v in d['variants'] if (c,v) in m];best=(max(vals) if d['higher_is_better'] else min(vals)) if vals else None
        for v in d['variants']:
            s=m.get((c,v));out.append(dict(case=c,variant=v,score=s,best=best,regret=str(abs(best-s)) if s is not None else None))
    return out
def split(d):
    m={r['group']:r['fold'] for r in d['assignments']}
    x=[(m[r[d['group_field']]]==d['holdout_fold'],dict(ordinal=i,row=r)) for i,r in enumerate(d['rows'])]
    return dict(train=[r for p,r in x if not p],holdout=[r for p,r in x if p])
def sample(d):
    def hashkey(s,id):
        def frame(x):
            raw=x.encode();return len(raw).to_bytes(8,'big')+raw
        return hashlib.sha256(b'atomloom:stratified-quota:v1\x00'+b''.join(map(frame,[d['namespace'],s,id]))).digest(),id
    out=[]
    for q in d['quotas']:
        s=q['stratum'];rows=[(i,r) for i,r in enumerate(d['rows']) if r[d['stratum_field']]==s]
        selected=sorted(rows,key=lambda x:hashkey(s,x[1][d['id_field']]))[:q['count']]
        out.extend(dict(ordinal=i,row=r) for i,r in selected)
    return out
OPS=[
 ('records.materialize_experiment_grid_int',{'rows':'records','cases':'array','variants':'array'},grid),
 ('records.pair_experiment_scores_int',{'rows':'records','cases':'array','left':'string','right':'string'},pair),
 ('records.compare_experiment_win_matrix_int',{'rows':'records','cases':'array','variants':'array','higher_is_better':'bool'},wins),
 ('records.case_regret_vectors_int',{'rows':'records','cases':'array','variants':'array','higher_is_better':'bool'},regret),
 ('records.materialize_group_fold_split',{'rows':'records','assignments':'records','group_field':'string','holdout_fold':'int64'},split),
 ('records.select_stratified_quota_sample',{'rows':'records','quotas':'records','id_field':'string','stratum_field':'string','namespace':'string'},sample)]
def cases(i,r):
    cs=list('abcd');vs=list('xyz');r.shuffle(cs);r.shuffle(vs)
    if i<=3:
        if i==1:vs=vs[:2]
        rows=[dict(case=c,variant=v,score=r.choice([MIN,MAX,-1,0,1])) for c in cs for v in vs if i==1 or r.randrange(2)];r.shuffle(rows)
        if i==1:return dict(rows=rows,cases=cs,left=vs[0],right=vs[1])
        d=dict(rows=rows,cases=cs,variants=vs)
        if i in (2,3):d['higher_is_better']=r.choice([True,False])
        return d
    if i==4:return dict(rows=[dict(g=r.choice('abc'),v=r.choice([None,False,0,MAX])) for _ in range(15)],assignments=[dict(group=k,fold=r.randrange(3)) for k in 'abc'],group_field='g',holdout_fold=r.randrange(3))
    rows=[dict(id=s+str(j),s=s,v=r.choice([MIN,MAX,False,None])) for s in 'abc' for j in range(5)];r.shuffle(rows)
    quotas=[dict(stratum=s,count=r.randrange(6)) for s in 'abc'];r.shuffle(quotas)
    return dict(rows=rows,quotas=quotas,id_field='id',stratum_field='s',namespace=r.choice(['a','ж','a:b']))
BAD=[
 dict(rows=[dict(case='missing',variant='a',score=1)],cases=['c'],variants=['a']),
 dict(rows=[],cases=['c'],left='a',right='b'),
 dict(rows=[],cases=['c'],variants=['a','a'],higher_is_better=True),
 dict(rows=[dict(case='c',variant='a',score=True)],cases=['c'],variants=['a'],higher_is_better=True),
 dict(rows=[dict(g='a')],assignments=[],group_field='g',holdout_fold=1),
 dict(rows=[],quotas=[dict(stratum='a',count=1)],id_field='id',stratum_field='s',namespace='test')]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1028)
    with tempfile.TemporaryDirectory(prefix="wave18-proof-") as tmp:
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
