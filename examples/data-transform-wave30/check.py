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
def frequent(d):
    from itertools import combinations
    ts=[set(r['items']) for r in d['transactions']];universe=sorted(set().union(*ts));out=[]
    for n in range(1,d['max_size']+1):
        for p in combinations(universe,n):
            support=sum(set(p)<=t for t in ts)
            if support>=d['min_support']:out.append(dict(items=list(p),support=support))
    return out
def ratio(n,d):
    if not d:return None
    f=Fraction(n,d);return dict(numerator=str(f.numerator),denominator=str(f.denominator))
def association(d):
    ts=[set(r['items']) for r in d['transactions']];out=[]
    for i,r in enumerate(d['rules']):
        a,b=set(r['antecedent']),set(r['consequent']);ac=sum(a<=t for t in ts);bc=sum(b<=t for t in ts);j=sum(a|b<=t for t in ts);n=len(ts)
        out.append(dict(ordinal=i,antecedent_count=ac,consequent_count=bc,joint_count=j,total=n,support=ratio(j,n),confidence=ratio(j,ac),lift=ratio(j*n,ac*bc)))
    return out
def inclusion(d):
    sets=[set(r['items']) for r in d['sets']]
    return [dict(subset=d['sets'][i]['name'],superset=d['sets'][j]['name'],subset_ordinal=i,superset_ordinal=j) for i,a in enumerate(sets) for j,b in enumerate(sets) if a<b and not any(a<c<b for c in sets)]
def diversity(d):
    w={r['item']:r['weight'] for r in d['weights']};sets=[set(r['items']) for r in d['rows']];covered=set();out=[];remaining=set(range(len(sets)))
    for _ in range(d['limit']):
        if not remaining:break
        i=max(remaining,key=lambda i:(sum(w[x] for x in sets[i]-covered),-i));new=sets[i]-covered;gain=sum(w[x] for x in new)
        if not gain:break
        remaining.remove(i);covered|=new
        out.append(dict(ordinal=i,marginal_weight=str(gain),new_items=sorted(new),covered_count=len(covered)))
    return out
def closures(d):
    ts=[set(r['items']) for r in d['transactions']];out=[]
    for i,q in enumerate(d['queries']):
        found=[t for t in ts if set(q)<=t];out.append(dict(ordinal=i,support=len(found),closure=sorted(set.intersection(*found)) if found else None))
    return out
def contrast(d):
    a,b=[[set(r['items']) for r in d[k]] for k in ['left','right']];out=[]
    for i,q in enumerate(d['queries']):
        l=sum(set(q)<=t for t in a);r=sum(set(q)<=t for t in b)
        out.append(dict(ordinal=i,left_count=l,right_count=r,left_total=len(a),right_total=len(b),difference=ratio(r*len(a)-l*len(b),len(a)*len(b))))
    return out
OPS=[
 ('records.enumerate_frequent_itemsets_int',{'transactions':'records','max_size':'int64','min_support':'int64'},frequent),
 ('records.evaluate_itemset_association_rules_int',{'transactions':'records','rules':'records'},association),
 ('records.build_itemset_inclusion_edges',{'sets':'records'},inclusion),
 ('records.select_diverse_itemset_coverage_int',{'rows':'records','weights':'records','limit':'int64'},diversity),
 ('records.compute_itemset_closures',{'transactions':'records','queries':'array'},closures),
 ('records.compare_itemset_support_int',{'left':'records','right':'records','queries':'array'},contrast)]
def cases(i,r):
    from itertools import combinations
    symbols=['a','b','c','d','ж'];pool=[list(c) for n in range(len(symbols)+1) for c in combinations(symbols,n)]
    def sets(n):return [dict(items=r.sample(x,len(x))) for x in r.choices(pool,k=n)]
    if i==0:return dict(transactions=sets(r.randrange(15)),max_size=r.randrange(1,4),min_support=r.randrange(1,6))
    if i==1:return dict(transactions=sets(r.randrange(1,15)),rules=[dict(antecedent=[a],consequent=[b]) for a,b in r.sample([(a,b) for a in symbols for b in symbols if a!=b],5)])
    if i==2:return dict(sets=[dict(name=f's{j}',items=r.sample(x,len(x))) for j,x in enumerate(r.sample(pool,r.randrange(10)))])
    if i==3:return dict(rows=sets(r.randrange(15)),weights=[dict(item=x,weight=r.choice([1,2,MAX])) for x in symbols],limit=r.randrange(1,7))
    queries=r.sample(pool,8)
    if i==4:return dict(transactions=sets(r.randrange(15)),queries=queries)
    return dict(left=sets(r.randrange(1,15)),right=sets(r.randrange(1,15)),queries=queries)
BAD=[
 dict(transactions=[dict(items=['a','a'])],max_size=2,min_support=1),
 dict(transactions=[dict(items=['a'])],rules=[dict(antecedent=['a'],consequent=['a'])]),
 dict(sets=[dict(name='a',items=[]),dict(name='b',items=[])]),
 dict(rows=[dict(items=['a'])],weights=[],limit=1),
 dict(transactions=[],queries=[['a'],['a']]),
 dict(left=[],right=[],queries=[])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1358)
    with tempfile.TemporaryDirectory(prefix="wave30-proof-") as tmp:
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
