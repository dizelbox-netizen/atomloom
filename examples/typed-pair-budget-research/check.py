"""Independent finite enumerators and optional exact-CLI dual format verification."""
from pathlib import Path
from itertools import combinations,permutations,product
from functools import lru_cache
import copy,hashlib,json,re,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
def load(n):return json.loads((ROOT/n).read_text())
def wire(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=False)
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b),(a,b)
        for p,q in zip(a,b):exact(p,q)
    else:assert a==b,(a,b)
def name(x):return type(x) is str and re.fullmatch(r'[A-Za-z0-9_.-]{1,64}',x) is not None
def reference(d):
    ops=d['signatures'];by={s['id']:s for s in ops};assert len(by)==len(ops)<=32
    universe=set(d['initial_sources'])
    assert len(universe)==len(d['initial_sources']) and all(map(name,universe))
    for op in ops:
        assert name(op['id']) and name(op['output']) and len(op['inputs'])<=4 and all(map(name,op['inputs']))
        assert type(op['cost']) is int and 0<=op['cost']<=1000000
        universe.update([op['output'],*op['inputs']])
    assert len(universe)<=12
    assert 1<=d['max_nodes']<=16
    def reach(src):
        seen={k:(0,None) for k in src}
        for round in range(1,13):
            nexts={}
            for op in sorted(ops,key=lambda x:x['id']):
                t=op['output']
                if t not in seen and set(op['inputs'])<=seen.keys():nexts.setdefault(t,(round,op['id']))
            if not nexts:break
            seen.update(nexts)
        return seen
    def closure(src):
        reached=reach(src)
        return dict(reachable=[dict(type=k,round=round,operation=op) for k,(round,op) in sorted(reached.items())],unreachable=sorted(universe-reached.keys()))
    prices={c['type']:c['cost'] for c in d['source_candidates']}
    assert len(prices)==len(d['source_candidates']) and not prices.keys()&set(d['initial_sources'])
    assert set(prices)<=universe and set(d['targets'])<=universe and d['target'] in universe
    targets=set(d['targets'])
    choices=[]
    for n in range(len(prices)+1):
        for keys in combinations(sorted(prices),n):
            avail=reach([*d['initial_sources'],*keys])
            if targets<=avail.keys():choices.append((sum(prices[k] for k in keys),n,keys,sorted(avail)))
    assert choices,'whole refusal on no feasible added source'
    cost,_,keys,avail=min(choices)
    source=dict(found=True,cost=cost,additions=list(keys),available=avail)
    ready=list(dict.fromkeys([*d['initial_sources'],*keys]))
    # Enumerate all ordered trees from all child-size partitions, no dynamic minimum.
    def splits(total,n):
        if n==0:
            if total==0:yield ()
        elif total>=n:
            for first in range(1,total-n+2):
                for tail in splits(total-first,n-1):yield (first,*tail)
    @lru_cache(None)
    def trees(t,n):
        out=[]
        if t in ready and n==1:out.append((0,dict(source=t)))
        for op in ops:
            if op['output']!=t:continue
            for sizes in splits(n-1,len(op['inputs'])):
                for children in product(*(trees(k,size) for k,size in zip(op['inputs'],sizes))):
                    out.append((op['cost']+sum(x[0] for x in children),dict(operation=op['id'],arguments=[x[1] for x in children])))
        return out
    candidates=[(cost,n,wire(tree),tree) for n in range(1,d['max_nodes']+1) for cost,tree in trees(d['target'],n)]
    if candidates:
        c,n,_,t=min(candidates,key=lambda x:x[:3]);tree=dict(found=True,cost=c,node_count=n,tree=t)
    else:tree=dict(found=False,cost=None,node_count=None,tree=None)
    count=dict(counts=[str(len(trees(d['target'],n))) for n in range(1,d['max_nodes']+1)])
    # Brute operation sequences, no subset-state recurrence.
    choices=[]
    for n in range(len(ops)+1):
        for steps in permutations(ops,n):
            have=set(ready)
            for op in steps:
                if op['output'] in have or not set(op['inputs'])<=have:break
                have.add(op['output'])
            else:
                if targets<=have:choices.append((sum(op['cost'] for op in steps),n,tuple(op['id'] for op in steps),sorted(have)))
    if choices:
        c,_,ids,have=min(choices);shared=dict(found=True,cost=c,operations=list(ids),available=have)
    else:shared=dict(found=False,cost=None,operations=None,available=None)
    # Independently recursively fingerprint authored expression structures.
    p=d['authored_plan'];types=p['inputs'].copy();base=len(types);fingerprints=[('input',i) for i in range(base)]
    old_to_new=list(range(base));unique_fingerprints=fingerprints.copy();steps=[];before=0
    for step in p['steps']:
        op=by[step['operation']];args=step['args'];assert len(args)==len(op['inputs'])
        assert all(type(a) is int and 0<=a<len(types) for a in args)
        assert [types[a] for a in args]==op['inputs']
        fingerprint=(op['id'],tuple(fingerprints[a] for a in args));types.append(op['output']);fingerprints.append(fingerprint);before+=op['cost']
        if fingerprint not in unique_fingerprints:
            unique_fingerprints.append(fingerprint);steps.append(dict(operation=op['id'],args=[old_to_new[a] for a in args]))
        old_to_new.append(unique_fingerprints.index(fingerprint))
    assert p['outputs'] and all(0<=x<len(types) for x in p['outputs'])
    normalized=dict(inputs=p['inputs'],steps=steps,outputs=[old_to_new[a] for a in p['outputs']])
    share=dict(**normalized,old_to_new=old_to_new,before_cost=before,after_cost=sum(by[s['operation']]['cost'] for s in steps))
    nt=normalized['inputs']+[by[x['operation']]['output'] for x in steps]
    k=d['mutation_step'];assert 0<=k<len(steps)
    target=by[steps[k]['operation']];mutations=[]
    for op in sorted(ops,key=lambda x:x['id']):
        if op['output']!=target['output']:continue
        for args in product(*(tuple(j for j in range(base+k) if nt[j]==t) for t in op['inputs'])):
            if op['id']==target['id'] and list(args)==steps[k]['args']:continue
            mutations.append(dict(operation=op['id'],args=list(args),cost_delta=op['cost']-target['cost']))
    sel=d['cut_selected'];assert sel and len(set(sel))==len(sel) and all(0<=x<len(steps) for x in sel);selected={base+x for x in sel}
    # Direct edge inspection + exhaustive path walk for selected/nonselected/selected.
    def users(k,inside):
        return [dict(step=j,port=port) for j,step in enumerate(steps) if ((j+base in selected)==inside) for port,a in enumerate(step['args']) if a==k]
    ins=[];outs=[]
    for j,t in enumerate(nt):
        if j not in selected and (u:=users(j,True)):ins.append(dict(node=j,type=t,consumers=u))
        if j in selected:
            u=users(j,False);pos=[p for p,a in enumerate(normalized['outputs']) if a==j]
            if u or pos:outs.append(dict(node=j,type=t,consumers=u,output_positions=pos))
    def reentry(node,outside):
        for child in [j+base for j,step in enumerate(steps) if node in step['args']]:
            if child in selected:
                if outside:return True
            elif reentry(child,True):return True
        return False
    cut=dict(inputs=ins,outputs=outs,nonconvex_reentry=any(reentry(n,False) for n in selected),selected_cost=sum(by[steps[j]['operation']]['cost'] for j in sel))
    return dict(initial_closure=closure(d['initial_sources']),missing_source=source,ready_sources=ready,ready_closure=closure(ready),tree=tree,shared=shared,tree_counts=count,share_authored=share,normalized_plan=normalized,mutation=dict(step=k,candidates=mutations),cut=cut)
def candidate(d):
    policy=d['policy'];assert policy in ('first','last','error')
    rows=d['rows'];indices={};keys=[x[d['key']] for x in rows];assert not keys or all(type(k) is type(keys[0]) and type(k) in (str,int) for k in keys)
    for j,k in enumerate(keys):
        if k in indices:
            assert policy!='error'
            if policy=='first':continue
        indices[k]=j
    unique=[rows[j] for j in sorted(indices.values())];n=len(unique)
    return dict(unique_rows=unique,unique_count=n,pair_upper_bound=n*n)
def bad_search(d):
    x=copy.deepcopy(d);x['source_candidates']=[];yield 'missing_source',x
    x=copy.deepcopy(d);x['signatures'].append(x['signatures'][0]);yield 'duplicate_signature',x
    x=copy.deepcopy(d);x['authored_plan']['steps'][0]['args'][0]=3;yield 'forward_reference',x
    x=copy.deepcopy(d);x['max_nodes']=0;yield 'invalid_size',x
    x=copy.deepcopy(d);x['cut_selected']=[0,0];yield 'duplicate_cut',x
def oracle():
    p=load('input.json');r=reference(p);exact(r,load('expected.json'))
    c=load('candidate-input.json');e=candidate(c);exact(e,load('candidate-expected.json'))
    assert r['missing_source']['additions']==['Key'] and r['missing_source']['cost']==1
    assert r['initial_closure']['unreachable']==['Count','Key','PairBudget','UniqueRows']
    assert r['tree']['cost']==9 and r['tree']['node_count']==11 and r['shared']['cost']==5
    assert r['tree_counts']['counts']==['0']*6+['1','0','2','0','1']
    assert r['share_authored']['before_cost']==9 and r['share_authored']['after_cost']==5
    assert r['mutation']['candidates']==[dict(operation='records.count_distinct',args=[0,1],cost_delta=4)]
    assert r['cut']['outputs']==[dict(node=4,type='Count',consumers=[dict(step=2,port=0),dict(step=2,port=1)],output_positions=[])]
    assert e['unique_count']==3 and e['pair_upper_bound']==9
    for name,x in bad_search(p):
        try:reference(x)
        except AssertionError:pass
        else:raise AssertionError(name)
    bad=copy.deepcopy(c);bad['policy']='error'
    try:candidate(bad)
    except AssertionError:pass
    else:raise AssertionError('duplicate key refusal')
    print('PASS abstract search 11 outputs + separate manual candidate 3 outputs; five search and one candidate adverse refusals; native pending')
    return p,c
def main():
    p,c=oracle()
    if sys.argv[1:]==['--oracle-only']:return
    assert len(sys.argv)==3
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(stem,fmt,path):return subprocess.run([str(cli),'run-text' if fmt=='loom' else 'run',str(ROOT/(stem+'.'+fmt)),'--input',str(path)],capture_output=True,timeout=30)
    for stem,inp,out in [('formula','input.json','expected.json'),('candidate','candidate-input.json','candidate-expected.json')]:
        a,b=[call(stem,f,ROOT/inp) for f in ('loom','json')]
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),load(out))
        print('native dual DSL PASS',stem)
    bad=copy.deepcopy(c);bad['policy']='error'
    cases=[('formula',n,x) for n,x in bad_search(p)]+[('candidate','duplicate_id',bad)]
    with tempfile.TemporaryDirectory(prefix='pair-budget-proof-') as td:
        f=Path(td)/'bad.json'
        for stem,n,x in cases:
            f.write_text(json.dumps(x))
            a,b=[call(stem,fmt,f) for fmt in ('loom','json')]
            assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(n,a,b)
            print('native whole refusal PASS',n)
if __name__=='__main__':main()
