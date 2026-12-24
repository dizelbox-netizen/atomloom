"""Independent exact synthetic sampled-state temporal evidence oracle."""
import argparse,json,hashlib,random,subprocess,tempfile,itertools
from pathlib import Path
M=10**15
names=['project_sampled_state_transition_brackets_int','project_sampled_state_run_bounds_int','group_sampled_state_pair_gap_bounds_int','audit_sampled_state_max_gap_int','project_sampled_state_at_cutoff_int','group_sampled_state_observation_coverage_int']
def groups(d):
    return {k:sorted((r['tick'],r['state']) for r in d['rows'] if r['entity']==k) for k in sorted({r['entity'] for r in d['rows']})}
def oracle(i,d):
    gs=groups(d);out=[]
    if i==4:
        for q in d['queries']:
            a=gs.get(q['entity'],[]);t=q['tick']
            b=max((x for x in a if x[0]<=t),default=(None,None));c=min((x for x in a if x[0]>=t),default=(None,None))
            out.append(dict(**q,before_tick=b[0],before_state=b[1],after_tick=c[0],after_state=c[1],exact_sample=b[0]==t))
        return out
    if i==5:
        for w in d['windows']:
            for k,a in gs.items():
                x=[(t,s) for t,s in a if w['start']<=t<w['end']]
                out.append(dict(window_id=w['id'],entity=k,sample_count=len(x),first_tick=x[0][0] if x else None,last_tick=x[-1][0] if x else None,observed_states=sorted({s for t,s in x})))
        return out
    for k,a in gs.items():
        if i==1:
            runs=[list(g) for _,g in itertools.groupby(a,key=lambda x:x[1])]
            for j,x in enumerate(runs):
                out.append(dict(entity=k,state=x[0][1],first_tick=x[0][0],last_tick=x[-1][0],sample_count=len(x),previous_different_tick=runs[j-1][-1][0] if j else None,next_different_tick=runs[j+1][0][0] if j+1<len(runs) else None))
            continue
        pairs=list(zip(a,a[1:]))
        if i==2:
            keys=sorted({(s,u) for ((t,s),(v,u)) in pairs})
            for s,u in keys:
                gaps=[v-t for ((t,b),(v,c)) in pairs if (b,c)==(s,u)]
                out.append(dict(entity=k,before_state=s,after_state=u,count=len(gaps),gap_sum=sum(gaps),min_gap=min(gaps),max_gap=max(gaps)))
            continue
        for ((t,s),(v,u)) in pairs:
            gap=v-t
            if i==0 and s!=u:out.append(dict(entity=k,before_tick=t,after_tick=v,before_state=s,after_state=u,gap=gap))
            if i==3 and gap>d['max_gap']:out.append(dict(entity=k,before_tick=t,after_tick=v,gap=gap,excess=gap-d['max_gap']))
    return out
def with_extra(i,d):
    d=dict(d)
    if i==3:d['max_gap']=5
    if i==4:d['queries']=[dict(id=str(j),entity=k,tick=t) for j,(k,t) in enumerate([('a',-M),('a',0),('a',M),('a',-1),('unknown',0),('🍊',2)])]
    if i==5:d['windows']=[dict(id='whole',start=-M,end=M),dict(id='part',start=0,end=5),dict(id='empty',start=100,end=101)]
    return d
def cases(i,rng):
    rows=[dict(entity=k,tick=t,state=s) for k,t,s in [('a',M,'b'),('a',-M,'a'),('a',0,'a'),('a',5,'b'),('🍊',2,'зима'),('a',7,'a'),('a',-5,'b')]]
    ds=[dict(rows=rows),dict(rows=[]),dict(rows=[dict(entity='a',tick=0,state='a')]),dict(rows=[dict(entity=str(k),tick=0,state='a') for k in range(64)])]
    for _ in range(21):
        rows=[]
        for k in ['a','🍊','z'][:rng.randrange(4)]:
            for t in rng.sample(range(-20,21),rng.randrange(12)):rows.append(dict(entity=k,tick=t,state=rng.choice(['a','b','зима'])))
        rng.shuffle(rows);ds.append(dict(rows=rows))
    return [with_extra(i,d) for d in ds]
def bad(i):
    row=dict(entity='a',tick=0,state='x');good=dict(rows=[row])
    ds=[dict(rows=[dict(row,tick=M+1)]),dict(rows=[dict(row,tick=-M-1)]),dict(rows=[dict(row,tick=True)]),dict(rows=[dict(row,state='')]),dict(rows=[dict(row,entity='')]),dict(rows=[dict(row,x=1)]),dict(rows=[row,row]),dict(rows=[dict(row,tick=j) for j in range(513)]),dict(rows=[dict(row,entity=str(j)) for j in range(65)])]
    ds=[with_extra(i,d) for d in ds]
    if i==3:ds += [dict(good,max_gap=x) for x in [-1,2*M+1]]
    if i==4:
        q=dict(id='q',entity='a',tick=0)
        ds += [dict(good,queries=x) for x in [[q,q],[dict(q,tick=M+1)],[dict(q,extra=1)],[dict(q,id='')],[dict(q,id=str(j)) for j in range(513)]]]
    if i==5:
        w=dict(id='w',start=0,end=1)
        ds += [dict(good,windows=x) for x in [[w,w],[dict(w,end=0)],[dict(w,start=-M-1)],[dict(w,extra=0)],[dict(w,id=str(j)) for j in range(33)]]]
    return ds
def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20)
    rng=random.Random(1898)
    with tempfile.TemporaryDirectory() as tmp:
        t=Path(tmp);src=t/'proof.loom';j=t/'proof.json';inp=t/'input.json'
        for i,name in enumerate(names):
            ports={'rows':'records'}
            if i==3:ports['max_gap']='int64'
            if i==4:ports['queries']='records'
            if i==5:ports['windows']='records'
            src.write_text('loom 1;\nformula proof;\n'+''.join(f'input {k}: {v};\n' for k,v in ports.items())+f'let result = records.{name}@1.0.0('+','.join(f'{k}=$inputs.{k}' for k in ports)+');\noutput result=$steps.result;\n')
            c=call('compile-text',src);assert c.returncode==0,c.stderr;j.write_bytes(c.stdout)
            for d in cases(i,rng):
                inp.write_text(json.dumps(d,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',j,'--input',inp)
                assert x.returncode==y.returncode==0 and not x.stderr and not y.stderr and x.stdout==y.stdout and json.loads(x.stdout)=={'result':oracle(i,d)},(i,d,x.stdout,y.stdout,x.stderr,y.stderr,oracle(i,d))
            refusals=bad(i)
            for d in refusals:
                inp.write_text(json.dumps(d,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',j,'--input',inp)
                assert x.returncode==y.returncode==1 and not x.stdout and not y.stdout,(i,d,x.stdout,y.stdout,x.stderr,y.stderr)
            print(f'records.{name} PASS 25 exact/{len(refusals)} whole refusals both DSL')
if __name__=='__main__':main()
