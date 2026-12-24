"""Independent synthetic ranked preference aggregation and graph evidence oracle."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MAX=(1<<63)-1
def weights(d,a,b):return sum(r['weight'] for r in d['rankings'] if r['ranking'].index(a)<r['ranking'].index(b))
def counts(d):
    return [dict(left=a,right=b,left_preferred=str(weights(d,a,b)),right_preferred=str(weights(d,b,a))) for a,b in itertools.combinations(d['candidates'],2)]
def scores(d):
    return [dict(candidate=c,score=str(sum(r['weight']*d['scores'][r['ranking'].index(c)] for r in d['rankings']))) for c in d['candidates']]
def strengths(d):
    cs=d['candidates'];edges={(a,b):weights(d,a,b) for a in cs for b in cs if a!=b and weights(d,a,b)>weights(d,b,a)}
    def strength(a,b):
        rest=[x for x in cs if x not in (a,b)];best=0
        for n in range(len(rest)+1):
            for perm in itertools.permutations(rest,n):
                path=(a,*perm,b);best=max(best,min(edges.get((x,y),0) for x,y in zip(path,path[1:])))
        return best
    return [dict(left=a,right=b,left_to_right=str(strength(a,b)),right_to_left=str(strength(b,a))) for a,b in itertools.combinations(cs,2)]
def elimination(d):
    active=d['candidates'][:];total=sum(r['weight'] for r in d['rankings']);rounds=[];winner=None;status='tie'
    while active:
        scores={c:sum(r['weight'] for r in d['rankings'] if next(x for x in r['ranking'] if x in active)==c) for c in active}
        rec=dict(counts=[dict(candidate=c,weight=str(scores[c])) for c in active],eliminated=None);rounds.append(rec)
        ma=max(scores,key=scores.get)
        if 2*scores[ma]>total:winner=ma;status='majority';break
        least=[c for c in active if scores[c]==min(scores.values())]
        if len(least)!=1:break
        rec['eliminated']=least[0];active.remove(least[0])
    return dict(rounds=rounds,winner=winner,status=status)
def components(d):
    cs=d['candidates'];edges={(a,b) for a in cs for b in cs if a!=b and weights(d,a,b)>weights(d,b,a)}
    def reach(a):
        seen={a};todo=[a]
        while todo:
            u=todo.pop()
            for x,v in edges:
                if x==u and v not in seen:seen.add(v);todo.append(v)
        return seen
    reaches={a:reach(a) for a in cs};groups=[]
    for a in cs:
        if any(a in g for g in groups):continue
        groups.append([b for b in cs if b in reaches[a] and a in reaches[b]])
    return [dict(members=g,incoming_components=sum(any((a,b) in edges for a in h for b in g) for h in groups if h!=g)) for g in groups]
def agreement(d):
    out=[]
    for i,p in enumerate(d['pairs']):
        cs=d['candidates'];n=len(cs)*(len(cs)-1)//2
        left={(a,b) for a,b in itertools.permutations(cs,2) if p['left'].index(a)<p['left'].index(b)}
        right={(a,b) for a,b in itertools.permutations(cs,2) if p['right'].index(a)<p['right'].index(b)}
        a=len(left&right);out.append(dict(ordinal=i,agreeing_pairs=a,disagreeing_pairs=n-a))
    return out
OPS=[
 ('records.build_pairwise_preference_counts_int',{'candidates':'array','rankings':'records'},counts),
 ('records.aggregate_ranked_preference_scores_int',{'candidates':'array','rankings':'records','scores':'array'},scores),
 ('records.compute_preference_strong_paths_int',{'candidates':'array','rankings':'records'},strengths),
 ('records.aggregate_ranked_preference_elimination_int',{'candidates':'array','rankings':'records'},elimination),
 ('records.compute_preference_majority_components_int',{'candidates':'array','rankings':'records'},components),
 ('records.compute_ranked_preference_pairwise_agreement_int',{'candidates':'array','pairs':'records'},agreement)]
def cases(i,r):
    cs=list('abcde')[:r.randrange(1,6)]
    def rank():return r.sample(cs,len(cs))
    if i==5:return dict(candidates=cs,pairs=[dict(left=rank(),right=rank()) for j in range(r.randrange(9))])
    d=dict(candidates=cs,rankings=[dict(ranking=rank(),weight=r.choice([1,2,3,MAX])) for _ in range(r.randrange(1,9))])
    if i==1:d['scores']=sorted([r.choice([0,1,2,MAX]) for _ in cs],reverse=True)
    return d
D=dict(candidates=['a','b'],rankings=[dict(ranking=['a','b'],weight=1)])
BAD=[dict(candidates=['a','b'],rankings=[dict(ranking=['a','a'],weight=1)]),dict(D,scores=[0,1]),dict(candidates=['a'],rankings=[dict(ranking=['a'],weight=0)]),dict(candidates=['a'],rankings=[]),dict(candidates=['a'],rankings=[dict(ranking=['z'],weight=1)]),dict(candidates=['a','b'],pairs=[dict(left=['a','b'],right=['a'])])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1658)
    with tempfile.TemporaryDirectory(prefix="wave39-proof-") as tmp:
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
