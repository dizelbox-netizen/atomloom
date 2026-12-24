"""Independent synthetic categorical sequence mining and prefix trie oracle."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def tok(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=False)
def mine(d,pairs):
    lists=[]
    for s in d['sequences']:
        xs=s['values']
        if pairs:
            matches=[[xs[i],xs[j]] for i,j in itertools.combinations(range(len(xs)),2) if j-i<=d['max_distance']]
        else:
            n=d['width'];matches=[xs[i:i+n] for i in range(len(xs)-n+1)]
        lists.append([tok(x) for x in matches])
    allkeys=[k for ls in lists for k in ls]
    return [dict(values=json.loads(k),occurrences=allkeys.count(k),support=sum(k in ls for ls in lists)) for k in dict.fromkeys(allkeys)]
def ngrams(d):return mine(d,False)
def pairs(d):return mine(d,True)
def starts(xs,p):return [i for i in range(len(xs)-len(p)+1) if tok(xs[i:i+len(p)])==tok(p)]
def disjoint(d):
    out=[];p=d['pattern'];n=len(p)
    for s in d['sequences']:
        a=starts(s['values'],p)
        valid=[t for k in range(len(a)+1) for t in itertools.combinations(a,k) if all(y-x>=n for x,y in zip(t,t[1:]))]
        best=min(valid,key=lambda t:(-len(t),t))
        out.extend(dict(key=s['key'],start=i,end=i+n) for i in best)
    return out
def context(d):
    p=d['pattern'];matches=[(s['key'],s['values'][i+len(p):]) for s in d['sequences'] for i in starts(s['values'],p)]
    nxt=[tok(v[0]) for _,v in matches if v]
    return dict(occurrences=len(matches),support=len({k for k,v in matches}),terminal=sum(not v for k,v in matches),continuations=[dict(value=json.loads(k),count=nxt.count(k)) for k in dict.fromkeys(nxt)])
def build(d):
    seqs=[s['values'] for s in d['sequences']]
    prefixes=list(dict.fromkeys([tok([])]+[tok(xs[:i]) for xs in seqs for i in range(1,len(xs)+1)]))
    return [dict(prefix=p,count=sum(tok(xs[:len(p)])==tok(p) for xs in seqs),terminal=sum(tok(xs)==tok(p) for xs in seqs)) for p in map(json.loads,prefixes)]
def query(d):
    out=[]
    for i,xs in enumerate(d['queries']):
        p=max((p for p in d['trie'] if tok(xs[:len(p['prefix'])])==tok(p['prefix'])),key=lambda p:len(p['prefix']))
        n=len(p['prefix']);out.append(dict(ordinal=i,matched_length=n,prefix_count=p['count'],exact_terminal_count=p['terminal'] if n==len(xs) else 0))
    return out
OPS=[
 ('records.discover_group_ngrams',{'sequences':'records','width':'int64'},ngrams),
 ('records.discover_group_precedence_pairs',{'sequences':'records','max_distance':'int64'},pairs),
 ('records.locate_disjoint_group_patterns',{'sequences':'records','pattern':'array'},disjoint),
 ('records.profile_group_context_continuations',{'sequences':'records','pattern':'array'},context),
 ('records.build_sequence_prefix_trie',{'sequences':'records'},build),
 ('records.match_sequence_prefix_trie',{'trie':'records','queries':'array'},query)]
def cases(i,r):
    # Repeated symbols and typed null, false, zero, integer/string identity.
    vs=[None,False,0,1,'1','a','b',MIN,MAX]
    seqs=[dict(key=str(j),values=[r.choice(vs) for _ in range(r.randrange(8))]) for j in range(r.randrange(7))]
    if i==0:return dict(sequences=seqs,width=r.randrange(2,5))
    if i==1:return dict(sequences=seqs,max_distance=r.randrange(1,6))
    if i in (2,3):
        p=[r.choice(vs) for _ in range(r.randrange(1,4))]
        if seqs and seqs[0]['values']:p=seqs[0]['values'][:len(p)]
        return dict(sequences=seqs,pattern=p)
    if i==4:return dict(sequences=seqs)
    qs=[s['values'][:r.randrange(len(s['values'])+1)] for s in seqs]+[[r.choice(vs) for _ in range(r.randrange(6))] for j in range(6)]
    return dict(trie=build(dict(sequences=seqs)),queries=qs)
BAD=[dict(sequences=[],width=1),dict(sequences=[],max_distance=0),dict(sequences=[],pattern=[]),dict(sequences=[dict(key='a',values=[{}])],pattern=[1]),dict(sequences=[dict(key='a',values=[]),dict(key='a',values=[])]),dict(trie=[dict(prefix=[],count=2,terminal=1)],queries=[])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1598)
    with tempfile.TemporaryDirectory(prefix="wave37-proof-") as tmp:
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
