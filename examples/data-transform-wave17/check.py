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
def votes(d):
    weights={r['source']:r['weight'] for r in d['weights']};out=[]
    for k in dict.fromkeys(r['key'] for r in d['rows']):
        rs=[r for r in d['rows'] if r['key']==k]
        counts={canonical(r['value']):sum(weights[y['source']] for y in rs if canonical(y['value'])==canonical(r['value'])) for r in rs}
        best=max(counts.values());w=[v for v,c in counts.items() if c==best];resolved=len(w)==1 and best>=d['min_weight']
        out.append(dict(key=k,resolved=resolved,value=json.loads(w[0]) if resolved else None,best_weight=best,observed_weight=sum(counts.values()),tied=len(w)>1))
    return out
def overlap(d):
    from itertools import combinations
    sets={s:{r['key'] for r in d['rows'] if r['source']==s} for s in d['sources']}
    return [dict(left_source=a,right_source=b,left_count=len(sets[a]),right_count=len(sets[b]),intersection=len(sets[a]&sets[b]),union=len(sets[a]|sets[b])) for a,b in combinations(d['sources'],2)]
def evidence(d):
    out=[];weights={r['field']:r['weight'] for r in d['fields']}
    for i,x in enumerate(d['left']):
        for j,y in enumerate(d['right']):
            common=[f for f in weights if f in x and f in y];matched=[f for f in common if canonical(x[f])==canonical(y[f])]
            score=sum(weights[f] for f in matched)
            if score>=d['min_weight']:out.append(dict(left_ordinal=i,right_ordinal=j,matched_weight=score,comparable_weight=sum(weights[f] for f in common),matched_fields=matched))
    return out
def mutual(d):
    pairs=d['pairs'];out=[]
    for i,x in enumerate(pairs):
        if all(i==j or (x['left_ordinal']!=y['left_ordinal'] and x['right_ordinal']!=y['right_ordinal']) or x['score']>y['score'] for j,y in enumerate(pairs)):
            out.append(dict(pair_ordinal=i,**x))
    return out
def presence(d):
    from collections import Counter
    patterns=[(r[d['group_field']],''.join('M' if f not in r else 'N' if r[f] is None else 'V' for f in d['fields'])) for r in d['rows']]
    return [dict(key=k,pattern=p,count=n) for (k,p),n in Counter(patterns).items()]
def vectors(d):
    after={r[d['key_field']]:r for r in d['after']}
    return [dict(key=r[d['key_field']],changes=[dict(field=f,before=r[f],after=after[r[d['key_field']]][f],delta=str(after[r[d['key_field']]][f]-r[f])) for f in d['fields']]) for r in d['before']]
OPS=[
 ('records.resolve_weighted_scalar_votes',{'rows':'records','weights':'records','min_weight':'int64'},votes),
 ('records.source_overlap_matrix',{'rows':'records','sources':'array'},overlap),
 ('records.match_weighted_field_evidence',{'left':'records','right':'records','fields':'records','min_weight':'int64'},evidence),
 ('records.match_mutual_best_pairs_int',{'pairs':'records'},mutual),
 ('records.group_field_presence_patterns',{'rows':'records','group_field':'string','fields':'array'},presence),
 ('records.keyed_numeric_change_vectors_int',{'before':'records','after':'records','key_field':'string','fields':'array'},vectors)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX]
    if i in (0,1):
        rows=[dict(key=k,source=s) for k in 'abcd' for s in 'xyz' if r.randrange(2)];r.shuffle(rows)
        if i==1:return dict(rows=rows,sources=['z','x','y'])
        for row in rows:row['value']=r.choice(vals)
        weights=[dict(source=s,weight=r.randrange(1,4)) for s in 'xyz']
        return dict(rows=rows,weights=weights,min_weight=r.randint(1,sum(x['weight'] for x in weights)))
    def row():return {f:r.choice(vals) for f in 'ab' if r.randrange(2)}
    if i==2:return dict(left=[row() for _ in range(8)],right=[row() for _ in range(7)],fields=[dict(field='b',weight=1),dict(field='a',weight=2)],min_weight=r.randrange(1,4))
    if i==3:return dict(pairs=[dict(left_ordinal=a,right_ordinal=b,score=r.choice([MIN,MAX,-1,0,1])) for a,b in r.sample([(i,j) for i in range(5) for j in range(4)],r.randrange(21))])
    if i==4:return dict(rows=[dict(g=r.choice('abc'),**row()) for _ in range(20)],group_field='g',fields=['b','a'])
    def numeric():return [dict(id=k,a=r.choice([MIN,MAX,-1,0,1]),b=r.choice([MIN,MAX,-1,0,1])) for k in 'abcd']
    a,b=numeric(),numeric();r.shuffle(b);return dict(before=a,after=b,key_field='id',fields=['b','a'])
BAD=[
 dict(rows=[],weights=[dict(source='a',weight=0)],min_weight=1),
 dict(rows=[dict(key='x',source='missing')],sources=['a','b']),
 dict(left=[dict(x=[])],right=[],fields=[dict(field='x',weight=1)],min_weight=1),
 dict(pairs=[dict(left_ordinal=-1,right_ordinal=0,score=1)]),
 dict(rows=[],group_field='g',fields=['x','x']),
 dict(before=[dict(id='a',x=1)],after=[dict(id='b',x=1)],key_field='id',fields=['x'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(998)
    with tempfile.TemporaryDirectory(prefix="wave17-proof-") as tmp:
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
