"""Independent synthetic relational discovery, tuple inclusion, decomposition and FD oracle."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def canon(x):return json.dumps(x,ensure_ascii=False,sort_keys=True,separators=(',',':'))
def tuplekey(r,fs):return canon([r[f] for f in fs])
def discover(d,fd):
    rows=d['rows'];fs=d['fields'];out=[]
    masks=sorted(range(0 if fd else 1,1<<len(fs)),key=lambda m:(m.bit_count(),m))
    for m in masks:
        subset=[f for i,f in enumerate(fs) if m>>i&1]
        if any(set(x['fields'])<=set(subset) for x in out):continue
        ok=all(tuplekey(a,subset)!=tuplekey(b,subset) or fd and canon(a[d['target']])==canon(b[d['target']]) for i,a in enumerate(rows) for b in rows[i+1:])
        if ok:out.append(dict(fields=subset))
    return out
def keys(d):return discover(d,False)
def determinants(d):return discover(d,True)
def inclusion(d):
    l=[tuplekey(r,d['left_fields']) for r in d['left']];r=[tuplekey(x,d['right_fields']) for x in d['right']]
    return [dict(tuple=json.loads(k),left_count=l.count(k),right_count=r.count(k),included=k in r) for k in dict.fromkeys(l)]
def decompose(d):
    lf,rf=d['left_fields'],d['right_fields'];rows=d['rows'];allf=list(dict.fromkeys(lf+rf));shared=set(lf)&set(rf)
    def project(fs):return [json.loads(k) for k in dict.fromkeys(canon({f:r[f] for f in fs}) for r in rows)]
    l,r=project(lf),project(rf)
    joined={canon(a|b) for a in l for b in r if all(canon(a[k])==canon(b[k]) for k in shared)};n=len(project(allf))
    return dict(left=l,right=r,source_distinct_count=n,join_distinct_count=len(joined),spurious_count=len(joined)-n,lossless=len(joined)==n)
def closure_set(seed,rules):
    seed=set(seed)
    while True:
        nxt=seed|{r['rhs'] for r in rules if set(r['lhs'])<=seed}
        if seed==nxt:return nxt
        seed=nxt
def closure(d):return [f for f in d['fields'] if f in closure_set(d['seed'],d['rules'])]
def cover(d):
    fs=d['fields'];original=d['rules'];rules=[dict(lhs=list(r['lhs']),rhs=r['rhs']) for r in original]
    for i,r in enumerate(rules):
        for f in fs:
            if f in r['lhs']:
                smaller=[x for x in r['lhs'] if x!=f]
                if r['rhs'] in closure_set(smaller,rules):r['lhs']=smaller
    i=0
    while i<len(rules):
        r=rules[i]
        if r['rhs'] in closure_set(r['lhs'],rules[:i]+rules[i+1:]):del rules[i]
        else:i+=1
    for n in range(len(fs)+1):
        for xs in itertools.combinations(fs,n):assert closure_set(xs,original)==closure_set(xs,rules)
    for i,r in enumerate(rules):
        assert r['rhs'] not in closure_set(r['lhs'],rules[:i]+rules[i+1:])
        for f in r['lhs']:assert r['rhs'] not in closure_set(set(r['lhs'])-{f},rules)
    return [dict(lhs=[f for f in fs if f in r['lhs']],rhs=r['rhs']) for r in rules]
OPS=[
 ('records.discover_minimal_keys',{'rows':'records','fields':'array'},keys),
 ('records.discover_minimal_determinants',{'rows':'records','fields':'array','target':'string'},determinants),
 ('records.audit_tuple_inclusion',{'left':'records','right':'records','left_fields':'array','right_fields':'array'},inclusion),
 ('records.decompose_binary_relation',{'rows':'records','left_fields':'array','right_fields':'array'},decompose),
 ('records.compute_attribute_closure',{'fields':'array','rules':'records','seed':'array'},closure),
 ('records.minimize_functional_dependency_cover',{'fields':'array','rules':'records'},cover)]
def cases(i,r):
    fs=['a','b','c'];vs=[None,False,0,True,1,MIN,MAX,'1','ё']
    def rows(n):return [dict(a=r.choice(vs),b=r.choice(vs),c=r.choice(vs)) for _ in range(n)]
    if i==0:return dict(rows=rows(r.randrange(1,10)),fields=fs)
    if i==1:return dict(rows=rows(r.randrange(1,10)),fields=fs[:2],target='c')
    if i==2:return dict(left=rows(r.randrange(10)),right=rows(r.randrange(10)),left_fields=['a','b'],right_fields=['b','c'])
    if i==3:return dict(rows=rows(r.randrange(10)),left_fields=r.choice([['a','b'],['a']]),right_fields=['b','c'])
    rs=[]
    for j in range(r.randrange(10)):
        rule=dict(lhs=sorted(r.sample(fs,r.randrange(4))),rhs=r.choice(fs))
        if rule not in rs:rs.append(rule)
    return dict(fields=fs,rules=rs,seed=r.sample(fs,r.randrange(4))) if i==4 else dict(fields=fs,rules=rs)
BAD=[dict(rows=[],fields=['a']),dict(rows=[dict(a=1)],fields=['a'],target='a'),dict(left=[],right=[],left_fields=['a'],right_fields=['a','b']),dict(rows=[dict(a=1)],left_fields=['a'],right_fields=['b']),dict(fields=['a'],rules=[],seed=['b']),dict(fields=['a'],rules=[dict(lhs=[],rhs='b')])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1568)
    with tempfile.TemporaryDirectory(prefix="wave36-proof-") as tmp:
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
