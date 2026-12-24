"""Exact synthetic multiclass probability evidence via two native DSL forms."""
import argparse,json,hashlib,random,subprocess,tempfile,copy
from pathlib import Path
from itertools import combinations
S=1000000
names=['project_multiclass_probability_decisions_int','project_multiclass_actual_rank_bounds_int','group_multiclass_top_confidence_calibration_int','group_multiclass_class_calibration_int','group_multiclass_pairwise_probability_margins_int','audit_multiclass_selective_thresholds_int']
def top(r,v):
    m=max(r['scores']); labels=[l for l,s in zip(v,r['scores']) if s==m]
    return m,labels
def oracle(i,d):
    v,rs=d['vocabulary'],d['rows']; cuts=d.get('cuts',[])
    def binrows(k,score):
        return [(r,score(r)) for r in rs if score(r)>=cuts[k] and (k==len(cuts)-1 or score(r)<cuts[k+1])]
    if i==0:
        return [dict(id=r['id'],top_labels=t,confidence=m,margin=m-sorted(r['scores'])[-2],certain_correct=t==[r['actual']],possible_correct=r['actual'] in t) for r in rs for m,t in [top(r,v)]]
    if i==1:
        return [dict(id=r['id'],actual=r['actual'],actual_score=s,best_rank=1+sum(x>s for x in r['scores']),worst_rank=sum(x>=s for x in r['scores'])) for r in rs for s in [r['scores'][v.index(r['actual'])]]]
    if i==2:
        return [dict(lower=c,count=len(b),confidence_sum=sum(s for r,s in b),certain_correct=sum(top(r,v)[1]==[r['actual']] for r,s in b),possible_correct=sum(r['actual'] in top(r,v)[1] for r,s in b)) for k,c in enumerate(cuts) for b in [binrows(k,lambda r:max(r['scores']))]]
    if i==3:
        return [dict(label=l,lower=c,count=len(b),score_sum=sum(s for r,s in b),actual_count=sum(r['actual']==l for r,s in b)) for j,l in enumerate(v) for k,c in enumerate(cuts) for b in [binrows(k,lambda r:r['scores'][j])]]
    if i==4:
        out=[]
        for a,b in combinations(v,2):
            rel=[(r['scores'][v.index(a)]-r['scores'][v.index(b)],r['actual']) for r in rs if r['actual'] in (a,b)]
            good=sum((x>0 and l==a) or (x<0 and l==b) for x,l in rel)
            bad=sum((x<0 and l==a) or (x>0 and l==b) for x,l in rel)
            out.append(dict(left=a,right=b,left_higher=sum(x>0 for x,l in rel),right_higher=sum(x<0 for x,l in rel),equal=sum(x==0 for x,l in rel),certain_correct=good,certain_incorrect=bad,absolute_margin_sum=sum(abs(x) for x,l in rel)))
        return out
    return [dict(threshold=c,accepted=len(a),abstained=len(rs)-len(a),minimum_errors=sum(r['actual'] not in t for r,t in a),maximum_errors=sum(t!=[r['actual']] for r,t in a)) for c in cuts for a in [[(r,t) for r in rs for m,t in [top(r,v)] if m>=c]]]
def cases(i,rng):
    v=['зима','a','🍊','b']
    ds=[dict(vocabulary=v,rows=[dict(id='1',actual=v[0],scores=[S,0,0,0]),dict(id='2',actual=v[1],scores=[500000,500000,0,0]),dict(id='3',actual=v[3],scores=[500000,500000,0,0]),dict(id='4',actual=v[3],scores=[250000]*4)]),dict(vocabulary=['a','b'],rows=[])]
    for n in (2,32):
        v=[str(k) for k in range(n)]
        ds.append(dict(vocabulary=v,rows=[dict(id='limit',actual=v[-1],scores=[S]+[0]*(n-1))]))
    for _ in range(21):
        v=[str(k) for k in range(rng.randrange(2,9))];rows=[]
        for j in range(rng.randrange(16)):
            z=sorted([0,S]+[rng.randrange(0,11)*100000 for _ in range(len(v)-1)])
            scores=[b-a for a,b in zip(z,z[1:])];rng.shuffle(scores);rows.append(dict(id=str(j),actual=rng.choice(v),scores=scores))
        ds.append(dict(vocabulary=v,rows=rows))
    if i in (2,3,5):
        for d in ds:d['cuts']=[0,250000,500000,S] 
    return ds
def bad(i):
    d=dict(vocabulary=['a','b'],rows=[dict(id='x',actual='a',scores=[S,0])])
    def r(**kw):return dict(d,rows=[dict(d['rows'][0],**kw)])
    out=[dict(d,vocabulary=['a','a']),dict(d,vocabulary=['a']),dict(d,vocabulary=[str(k) for k in range(33)],rows=[]),dict(d,rows=d['rows']*2),r(actual='unknown'),r(id=''),r(scores=[S]),r(scores=[S-1,0]),r(scores=[S+1,-1]),r(scores=[True,S-1]),r(extra=0),dict(d,rows=[dict(id=str(j),actual='a',scores=[S,0]) for j in range(513)])]
    if i in (2,3,5):
        out=[dict(x,cuts=[0,S]) for x in out]
        out += [dict(d,cuts=c) for c in ([],[1],[0,0],[0,S+1],[0,100,50],list(range(33)),[0,True])]
    return out
def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20)
    rng=random.Random(1868)
    with tempfile.TemporaryDirectory() as tmp:
        t=Path(tmp);src=t/'source.loom';j=t/'source.json';inp=t/'input.json'
        for i,name in enumerate(names):
            ports={'rows':'records','vocabulary':'array'}
            if i in (2,3,5):ports['cuts']='array'
            src.write_text('loom 1;\nformula proof;\n'+''.join(f'input {k}: {v};\n' for k,v in ports.items())+f'let result = records.{name}@1.0.0('+','.join(f'{k}=$inputs.{k}' for k in ports)+');\noutput result=$steps.result;\n')
            c=call('compile-text',src);assert c.returncode==0,c.stderr;j.write_bytes(c.stdout)
            tests=cases(i,rng);refusals=bad(i)
            for d in tests+refusals:
                inp.write_text(json.dumps(d,ensure_ascii=False,separators=(',',':')))
                x,y=call('run-text',src,'--input',inp),call('run',j,'--input',inp)
                if d in refusals:assert x.returncode==y.returncode==1 and not x.stdout and not y.stdout,(i,d,x.stdout,y.stdout,x.stderr,y.stderr)
                else:assert x.returncode==y.returncode==0 and not x.stderr and not y.stderr and x.stdout==y.stdout and json.loads(x.stdout)=={'result':oracle(i,d)},(i,d,x.stdout,y.stdout,x.stderr,y.stderr,oracle(i,d))
            print(f'records.{name} PASS {len(tests)} exact/{len(refusals)} whole refusals both DSL')
if __name__=='__main__':main()
