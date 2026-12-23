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
def diff(d):
    out=[]
    other={r[d['key_field']]:r for r in d['after']}
    for r in d['before']:
        key=r[d['key_field']];s=other[key]
        for f in sorted((r.keys()|s.keys())-{d['key_field']}):
            b=dict(present=f in r,value=r.get(f));a=dict(present=f in s,value=s.get(f))
            if canonical(b)!=canonical(a):out.append(dict(key=key,field=f,before=b,after=a))
    return out
def inverse(d):return [dict(key=p['key'],field=p['field'],before=p['after'],after=p['before']) for p in reversed(d['patches'])]
def expand(d):return [dict(ordinal=i,left_ordinal=p['left_ordinal'],right_ordinal=p['right_ordinal'],left=d['left'][p['left_ordinal']],right=d['right'][p['right_ordinal']]) for i,p in enumerate(d['pairs'])]
def factor(d):
    reps=[];mapping=[]
    for row in d['rows']:
        if canonical(row) not in [canonical(x) for x in reps]:reps.append(row)
        mapping.append([canonical(x) for x in reps].index(canonical(row)))
    return dict(representatives=reps,mapping=mapping)
def unfactor(d):return [d['representatives'][i] for i in d['mapping']]
def rolling(d):
    out=[]
    for i,row in enumerate(d['rows']):
        same=[r[d['value_field']] for r in d['rows'][:i+1] if r[d['group_field']]==row[d['group_field']]][-d['width']:]
        out.append(dict(ordinal=i,count=len(set(map(canonical,same))),window_count=len(same)))
    return out
OPS=[
 ('records.build_checked_field_patches',{'before':'records','after':'records','key_field':'string'},diff),
 ('records.invert_checked_field_patches',{'patches':'records','key_field':'string'},inverse),
 ('records.expand_match_pairs',{'left':'records','right':'records','pairs':'records'},expand),
 ('records.factor_representative_rows',{'rows':'records'},factor),
 ('records.expand_representative_rows',{'representatives':'records','mapping':'array'},unfactor),
 ('records.group_rolling_distinct_count',{'rows':'records','group_field':'string','value_field':'string','width':'int64'},rolling)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX]
    def row(k):return dict(id=k,**{f:r.choice(vals+[[1,False],{'x':None}]) for f in 'xy' if r.randrange(2)})
    before=[row(k) for k in 'abc'];after=[row(k) for k in 'abc'];r.shuffle(after)
    d=dict(before=before,after=after,key_field='id')
    if i==0:return d
    if i==1:return dict(patches=diff(d),key_field='id')
    if i==2:return dict(left=before,right=after,pairs=[dict(left_ordinal=r.randrange(3),right_ordinal=r.randrange(3)) for _ in range(12)])
    pool=[row(k) for k in 'abc'];rows=[r.choice(pool) for _ in range(r.randrange(15))]
    if i==3:return dict(rows=rows)
    if i==4:return factor(dict(rows=rows))
    return dict(rows=[dict(g=r.choice('abc'),v=r.choice(vals)) for _ in range(20)],group_field='g',value_field='v',width=r.randrange(1,8))
BAD=[
 dict(before=[dict(id='a')],after=[],key_field='id'),
 dict(patches=[dict(key='a',field='id',before=dict(present=False,value=None),after=dict(present=True,value='b'))],key_field='id'),
 dict(left=[],right=[],pairs=[dict(left_ordinal=0,right_ordinal=0)]),
 dict(rows=[None]),
 dict(representatives=[dict(x=1)],mapping=[]),
 dict(rows=[dict(g='a')],group_field='g',value_field='v',width=1)]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(908)
    with tempfile.TemporaryDirectory(prefix="wave14-proof-") as tmp:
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
