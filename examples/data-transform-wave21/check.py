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
def page(d):
    fields=d['key_fields'];key=lambda r:tuple(r[f] for f in fields)
    xs=[r for r in d['rows'] if not d['cursor'] or key(r)>tuple(d['cursor'])]
    more=len(xs)>d['limit'];rows=xs[:d['limit']]
    return dict(rows=rows,has_more=more,next_cursor=list(key(rows[-1])) if more else None)
def postings(d):
    vals=[canonical(r[d['field']]) for r in d['rows']]
    return [dict(value=json.loads(v),ordinals=[i for i,x in enumerate(vals) if x==v]) for v in dict.fromkeys(vals)]
def quorum(d):
    out=[]
    for i in range(d['universe_count']):
        matched=[j for j,p in enumerate(d['postings']) if i in p]
        if len(matched)>=d['quorum']:out.append(dict(ordinal=i,support_count=len(matched),posting_ordinals=matched))
    return out
def groups(d):
    rows=d['rows'];return [(k,[(i,r) for i,r in enumerate(rows) if r[d['group_field']]==k]) for k in dict.fromkeys(r[d['group_field']] for r in rows)]
def patterns(d):
    out=[];pattern=list(map(canonical,d['pattern']))
    for k,g in groups(d):
        n=len(pattern);vals=[canonical(r[d['value_field']]) for _,r in g]
        out.extend(dict(key=k,ordinals=[i for i,_ in g[j:j+n]]) for j in range(len(g)-n+1) if vals[j:j+n]==pattern)
    return sorted(out,key=lambda x:x['ordinals'][0])
def windows(d):
    out=[]
    for k,g in groups(d):
        out.extend(dict(key=k,ordinals=[i for i,_ in g[j:j+d['width']]]) for j in range(0,len(g)-d['width']+1,d['stride']))
    return sorted(out,key=lambda x:x['ordinals'][0])
def transitions(d):
    from collections import Counter
    out=[]
    for k,g in groups(d):
        vals=[canonical(r[d['value_field']]) for _,r in g]
        counts=Counter(zip(vals,vals[1:]));den=Counter(vals[:-1])
        out.extend(dict(key=k,**{'from':json.loads(a),'to':json.loads(b),'count':n,'outgoing_count':den[a]}) for (a,b),n in counts.items())
    return out
OPS=[
 ('records.select_keyset_page',{'rows':'records','key_fields':'array','key_kinds':'array','cursor':'array','limit':'int64'},page),
 ('records.build_scalar_postings',{'rows':'records','field':'string'},postings),
 ('records.query_posting_quorum',{'postings':'array','universe_count':'int64','quorum':'int64'},quorum),
 ('records.match_grouped_scalar_patterns',{'rows':'records','group_field':'string','value_field':'string','pattern':'array'},patterns),
 ('records.enumerate_group_windows',{'rows':'records','group_field':'string','width':'int64','stride':'int64'},windows),
 ('records.group_transition_matrix',{'rows':'records','group_field':'string','value_field':'string'},transitions)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX,'ж']
    if i==0:
        pool=[(g,n) for g in ['a','ж','z'] for n in [MIN,-1,0,1,MAX]]
        rows=[dict(g=g,n=n,v=r.choice(vals)) for g,n in sorted(r.sample(pool,r.randrange(len(pool)+1)))]
        return dict(rows=rows,key_fields=['g','n'],key_kinds=['string','int64'],cursor=list(r.choice(pool)) if r.randrange(2) else [],limit=r.randrange(1,6))
    if i==1:return dict(rows=[dict(v=r.choice(vals)) for _ in range(20)],field='v')
    if i==2:
        n=r.randrange(15);lists=[sorted(r.sample(range(n),r.randrange(n+1))) for _ in range(r.randrange(1,8))]
        return dict(postings=lists,universe_count=n,quorum=r.randrange(1,len(lists)+1))
    d=dict(rows=[dict(g=r.choice('abc'),v=r.choice(vals)) for _ in range(20)],group_field='g')
    if i==4:d.update(width=r.randrange(1,7),stride=r.randrange(1,4))
    else:
        d['value_field']='v'
        if i==3:d['pattern']=[r.choice(vals) for _ in range(r.randrange(1,4))]
    return d
BAD=[
 dict(rows=[dict(id=1),dict(id=1)],key_fields=['id'],key_kinds=['int64'],cursor=[],limit=1),
 dict(rows=[{}],field='v'),
 dict(postings=[[0,0]],universe_count=1,quorum=1),
 dict(rows=[],group_field='g',value_field='v',pattern=[]),
 dict(rows=[],group_field='g',width=0,stride=1),
 dict(rows=[dict(g='a')],group_field='g',value_field='v')]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1088)
    with tempfile.TemporaryDirectory(prefix="wave21-proof-") as tmp:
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
