"""Independent finite Python model and optional exact native CLI dual-DSL gate."""
from pathlib import Path
from collections import Counter
import copy, hashlib, json, subprocess, sys, tempfile
ROOT=Path(__file__).resolve().parent
def load(n):return json.loads((ROOT/n).read_text())
def wire(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=False)
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b),(a,b)
        for p,q in zip(a,b):exact(p,q)
    else:assert a==b,(a,b)
def compat(writer,reader):
    w={x['id']:x for x in writer};issues=[]
    for r in sorted(reader,key=lambda x:x['id']):
        a=w.get(r['id'])
        if a is None:
            if r['required'] and not r['has_default']:issues.append(dict(id=r['id'],reason='missing_required'))
            continue
        if a['kind']!=r['kind'] and not (a['kind']=='records' and r['kind']=='array'):issues.append(dict(id=r['id'],reason='kind'))
        if a['nullable'] and not r['nullable']:issues.append(dict(id=r['id'],reason='nullable'))
        if not a['required'] and r['required'] and not r['has_default']:issues.append(dict(id=r['id'],reason='optional_writer'))
    return dict(compatible=not issues,issues=issues)
def migrate(rows,w,r):
    assert compat(w,r)['compatible']
    old={x['name']:x for x in w};new={x['id']:x for x in r};out=[]
    for row in rows:
        assert set(row)<=set(old)
        assert all(not x['required'] or x['name'] in row for x in w)
        present={}
        for n,v in row.items():
            f=old[n];assert f['kind'] in ('string','int64')
            assert (v is None and f['nullable']) or type(v) is {'string':str,'int64':int}[f['kind']]
            present[f['id']]=v
        out.append({x['name']:present[k] if k in present else x['default'] for k,x in new.items() if k in present or x['has_default']})
    return dict(rows=out,retired_field_ids=sorted(set(x['id'] for x in w)-set(new)))
def coverage_check(d):
    # Independent unit-offset enumeration, only small synthetic frontiers.
    declared={x['tx']:x for x in d['declarations']}
    frontiers={x['partition']:range(x['start'],x['end']) for x in d['frontiers']}
    assert len(declared)==len(d['declarations']) and len(frontiers)==len(d['frontiers'])
    expected={(x['tx'],s) for x in d['declarations'] for s in x['partitions']}
    got=set();counts={s:Counter() for s in frontiers}
    for x in d['batches']:
        k=(x['tx'],x['partition']);assert k in expected and k not in got;got.add(k)
        assert x['committed']==declared[x['tx']]['committed']
        if x['committed']:counts[x['partition']].update(range(x['start'],x['end']))
    assert got==expected
    for s,r in frontiers.items():assert counts[s]==Counter(r)
    assert sorted(x['tx'] for x in d['declarations'] if x['committed'])==sorted(x['tx'] for x in d['transactions'])
    return dict(valid=True,missing=[],status_mismatch=[],gaps=[],overlaps=[],outside=[])
def envelope(x):return dict(id=x['id'],version=x['version'],value={k:v for k,v in x.items() if k not in ('id','version')})
def rows(x):return [dict(id=r['id'],version=r['version'],**r['value']) for r in x]
def packed(c):return [dict(row=json.loads(k),count=v) for k,v in sorted(c.items()) if v]
def diff(b,a):
    x=Counter(a);x.subtract(b);return packed(x)
def reference(d):
    cov=coverage_check(d);w=d['writer_schema'];r=d['reader_schema'];mig=migrate(d['previous'],w,r)
    baseline=sorted(mig['rows'],key=lambda x:x['id'])
    state={x['id']:{k:v for k,v in envelope(x).items() if k!='id'} for x in baseline};assert len(state)==len(baseline)
    receipts=[];seen=set()
    for tx in d['transactions']:
        assert tx['tx'] not in seen and tx['events'];seen.add(tx['tx'])
        for e in tx['events']:
            k=e['id'];b=e['before'];a=e['after'];exact(state.get(k),b);assert a is not None or b is not None
            if a is None:del state[k]
            else:
                assert a['version']==(1 if b is None else b['version']+1)
                state[k]=copy.deepcopy(a)
        receipts.append(dict(tx=tx['tx'],event_count=len(tx['events']),row_count=len(state)))
    versioned=[dict(id=k,**state[k]) for k in sorted(state)]
    after=migrate(rows(versioned),r,r)['rows']
    B={x['id']:x for x in baseline};A={x['id']:x for x in after}
    changes=[dict(id=k,before=B.get(k),after=A[k]) for k in A if B.get(k)!=A[k]]+[dict(id=k,before=B[k],after=None) for k in B if k not in A]
    unchanged=[x for x in after if x['id'] not in {e['id'] for e in changes}]
    b=Counter(map(wire,baseline));a=Counter(map(wire,after))
    # Old multiset_diff preserves first occurrence from before, then after.
    delta=[dict(row=json.loads(k),count=a[k]-b[k]) for k in dict.fromkeys([*map(wire,baseline),*map(wire,after)]) if a[k]!=b[k]]
    def group(L):
        G={}
        for x in L:G.setdefault(x['source'],[]).append(x['price'])
        return {k:dict(key=k,count=len(v),sum=str(sum(v)),min=min(v),max=max(v)) for k,v in G.items()}
    gb,ga=group(baseline),group(after)
    groups=[dict(before=gb.get(k),after=ga.get(k)) for k in sorted(gb.keys()|ga.keys()) if gb.get(k)!=ga.get(k)]
    def support(L):return Counter(x['house'] for x in L)
    db,da=support(baseline),support(after)
    distinct=[dict(row=dict(house=k),before_support=db[k],after_support=da[k],membership_delta=int(da[k]>0)-int(db[k]>0)) for k in sorted(db.keys()|da.keys()) if db[k]!=da[k]]
    def top(L):return Counter(map(wire,sorted(L,key=lambda x:(-x['price'],wire(x)))[:d['top_k']]))
    def joined(L):
        out=[]
        for x in L:
            matches=[m for m in d['source_labels'] if x['source']==m['source']]
            out.extend(wire(dict(left=x,right=m)) for m in (matches or [None]))
        return Counter(out)
    return dict(compatibility=dict(old_to_new=compat(w,r),new_to_old=compat(r,w)),coverage=cov,migrated=mig,receipts=receipts,versioned_state=versioned,registry=after,changes=changes,net_unchanged=unchanged,signed_delta=delta,reconciled_bag=dict(state=packed(a)),group_change=dict(changes=groups),house_support_change=dict(changes=distinct),top_change=dict(delta=diff(top(baseline),top(after))),source_label_change=dict(delta=diff(joined(baseline),joined(after))))
def bad_cases(i):
    x=copy.deepcopy(i);x['frontiers'][1]['end']+=1;yield 'gap',x
    x=copy.deepcopy(i);x['transactions'][0]['tx']='unmatched';yield 'unmatched_tx',x
    x=copy.deepcopy(i);x['transactions'][0]['events'][0]['before']['value']['price']+=1;yield 'stale_before_image',x
    x=copy.deepcopy(i);x['transactions'][0]['events'][0]['after']['version']+=1;yield 'wrong_version',x
    x=copy.deepcopy(i);x['transactions'][0]['events'][0]['after']['value']['price']='bad';yield 'bad_type',x
    x=copy.deepcopy(i);x['reader_schema'][4]['kind']='string';yield 'incompatible_schema',x
def oracle():
    i1,i2=load('input.json'),load('input-next.json');a,b=reference(i1),reference(i2)
    exact(i2['previous'],a['registry'])
    exact(a,load('expected.json'));exact(b,load('expected-next.json'))
    assert [x['id'] for x in a['registry']]==['A:1','B:1','B:2','B:3']
    assert [x['id'] for x in a['net_unchanged']]==['B:1','B:2']
    assert [x for x in a['changes'] if x['after'] is None][0]['id']=='A:2'
    assert next(x for x in a['changes'] if x['id']=='A:1')['after']['price']==90
    assert a['compatibility']['new_to_old']=={'compatible':False,'issues':[{'id':6,'reason':'missing_required'}]}
    assert next(x for x in a['group_change']['changes'] if x['after']['key']=='A')['after']['sum']=='90'
    assert any(x['row']['right'] is None for x in a['source_label_change']['delta'])
    assert [x['id'] for x in b['net_unchanged']]==['A:1','B:1']
    assert [x['id'] for x in b['registry']]==['A:1','B:1','B:2']
    for name,x in bad_cases(i1):
        try:reference(x)
        except AssertionError:pass
        else:raise AssertionError('accepted adverse case '+name)
    print('PASS 2 consecutive synthetic registry runs, exact 14 outputs each, 6 independent adverse refusals; native pending')
    return i1
def main():
    i1=oracle()
    if sys.argv[1:]==['--oracle-only']:return
    assert len(sys.argv)==3
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(path,fmt):return subprocess.run([str(cli),'run-text' if fmt=='loom' else 'run',str(ROOT/('formula.'+fmt)),'--input',str(path)],capture_output=True,timeout=30)
    for inp,expected in [('input.json','expected.json'),('input-next.json','expected-next.json')]:
        a,b=[call(ROOT/inp,f) for f in ('loom','json')]
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b)
        exact(json.loads(a.stdout),load(expected));print('native dual DSL PASS',inp)
    with tempfile.TemporaryDirectory(prefix='synthetic-registry-check-') as td:
        p=Path(td)/'bad.json'
        for name,x in bad_cases(i1):
            p.write_text(json.dumps(x))
            a,b=[call(p,f) for f in ('loom','json')]
            assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(name,a,b)
            print('native whole refusal PASS',name)
if __name__=='__main__':main()
