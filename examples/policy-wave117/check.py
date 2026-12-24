"""Independent finite synthetic policy/evidence references; no real authorization."""
from pathlib import Path
from itertools import combinations,product
from collections import defaultdict,deque
import json,sys,tempfile,hashlib,subprocess,random
ROOT=Path(__file__).resolve().parent
OPS=[
 ('shadow','policy.audit_decision_shadow_certificates',dict(cases='records',rules='records',default='string'),'y117Shadow'),
 ('diff','policy.compare_declared_decision_lists',dict(cases='records',before='records',after='records',before_default='string',after_default='string'),'y117Diff'),
 ('priority','policy.audit_equal_priority_decision_ambiguity_int',dict(cases='records',rules='records',default='string'),'y117Priority'),
 ('equivalent','policy.minimum_equivalent_decision_subsequence',dict(cases='records',rules='records',default='string'),'y117Equivalent'),
 ('override','policy.minimum_conservative_reject_overrides_int',dict(cases='records',overrides='records'),'y117Override'),
 ('roles','policy.audit_declared_role_capability_separation',dict(roles='records',subjects='records',conflicts='records'),'y117Roles'),
 ('review','policy.maximum_independent_reviewer_slot_evidence',dict(slots='records',evidence='array',conflicts='records'),'y117Review'),
 ('approval','policy.audit_pinned_approval_time_revocation_int',dict(approvals='records',revocations='records',requests='records'),'y117Approval'),
 ('budget','policy.replay_multidimensional_reservation_evidence_int',dict(budget='array',events='records',horizon='int64'),'y117Budget'),
 ('delegation','policy.audit_declared_delegation_attenuation_int',dict(grants='records'),'y117Delegation'),
 ('obligation','policy.audit_decision_obligation_evidence',dict(cases='records',obligations='records'),'y117Obligation')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def subsets(a):return [x for k in range(len(a)+1) for x in combinations(a,k)]
def case(id,*v):return dict(id=id,values=list(v))
def rule(w,d,p=None):return dict(when=w,decision=d,**({} if p is None else dict(priority=p)))
def match(c,r):return all(w is None or v in w for v,w in zip(c['values'],r['when']))
def decide(c,r,default,ids=None):
    if ids is None:ids=range(len(r))
    i=next((i for i in ids if match(c,r[i])),None)
    return (default,None) if i is None else (r[i]['decision'],i)
def shadow(d):
    a=d['cases'];r=d['rules'];w=[decide(c,r,d['default']) for c in a];matched=[{i for i,c in enumerate(a) if match(c,x)} for x in r];rows=[];pairs=[]
    for i,x in enumerate(r):
        n=len(matched[i]);win=sum(j==i for _,j in w);s='unmatched' if n==0 else 'reachable' if win else 'shadowed';cert=None
        if s=='shadowed':cert=list(next(b for b in subsets(list(range(i))) if matched[i]<=set().union(*(matched[j] for j in b))))
        rows.append(dict(ordinal=i,matched=n,first_match=win,status=s,cover_certificate=cert))
        for j in range(i+1,len(r)):
            z=matched[i]&matched[j]
            if z and x['decision']!=r[j]['decision']:pairs.append(dict(left=i,right=j,count=len(z),witness=a[min(z)]['id']))
    return dict(rules=rows,differing_overlaps=pairs,cases=[dict(id=c['id'],decision=z,rule=i) for c,(z,i) in zip(a,w)])
def diff(d):
    rows=[];counts=defaultdict(int)
    for c in d['cases']:
        x,i=decide(c,d['before'],d['before_default']);y,j=decide(c,d['after'],d['after_default']);counts[x+'->'+y]+=1
        if x!=y:rows.append(dict(id=c['id'],before=x,after=y,before_rule=i,after_rule=j))
    return dict(changes=rows,transition_counts=dict(counts))
def priority(d):
    rows=[]
    for c in d['cases']:
        a=[(x['priority'],i,x['decision']) for i,x in enumerate(d['rules']) if match(c,x)];p=min((z[0] for z in a),default=None);b=[z for z in a if z[0]==p]
        rows.append(dict(id=c['id'],priority=p,rules=[i for _,i,_ in b],possible_decisions=sorted({s for _,_,s in b}) if b else [d['default']]))
    return dict(ambiguous_cases=sum(len(x['possible_decisions'])>1 for x in rows),cases=rows)
def equivalent(d):
    r=d['rules'];a=d['cases'];w=[decide(c,r,d['default'])[0] for c in a]
    b=next(x for x in subsets(list(range(len(r)))) if [decide(c,r,d['default'],x)[0] for c in a]==w)
    return dict(selected=list(b),count=len(b),case_count=len(a))
def override(d):
    a=d['cases'];r=d['overrides'];options=[]
    for s in subsets(list(range(len(r)))):
        v=['reject' if any(match(c,r[j]) for j in s) else c['baseline'] for c in a]
        if all((c['requirement']!='prohibited' or z=='reject') and (c['requirement']!='preserve' or z==c['baseline']) for c,z in zip(a,v)):options.append((sum(r[i]['cost'] for i in s),len(s),s))
    if not options:return dict(feasible=False,selected=[],cost=None)
    cost,_,s=min(options);return dict(feasible=True,selected=list(s),cost=cost)
def role(id,p,c):return dict(id=id,parents=p,capabilities=c)
def pair(a,b):return dict(left=a,right=b)
def roles(d):
    rr={x['id']:x for x in d['roles']};out=[]
    for x in d['subjects']:
        q=deque([tuple([r]) for r in x['roles']]);seen=set();cap={}
        while q:
            p=q.popleft();r=p[-1]
            if r in seen:continue
            seen.add(r)
            for c in rr[r]['capabilities']:cap.setdefault(c,list(p))
            q.extend(p+(s,) for s in rr[r]['parents'])
        bad=[]
        for z in d['conflicts']:
            a,b=sorted([z['left'],z['right']])
            if a in cap and b in cap:bad.append(dict(left=a,right=b,left_path=cap[a],right_path=cap[b]))
        out.append(dict(id=x['id'],capabilities=sorted(cap),conflicts=bad))
    return dict(subjects=out)
def review(d):
    a=d['slots'];e=sorted(d['evidence']);bad={frozenset(x.values()) for x in d['conflicts']};options=[]
    for p in product(*(list(range(len(e)))+[len(e)] for _ in a)):
        chosen=[e[j] for j in p if j<len(e)]
        if len(set(chosen))!=len(chosen) or any(x<=set(chosen) for x in bad):continue
        if any(j<len(e) and e[j] not in x['eligible'] for x,j in zip(a,p)):continue
        options.append((-len(chosen),p))
    n,p=min(options);return dict(matched=-n,complete=-n==len(a),slots=[dict(slot=x['id'],reviewer=e[j] if j<len(e) else None) for x,j in zip(a,p)])
def pin(s='s',a='a',p='scope',r='req'):return dict(subject=s,action=a,scope=p,request=r)
def approval(d):
    rev=defaultdict(list)
    for x in d['revocations']:rev[x['approval']].append(x['tick'])
    rows=[]
    for i,x in enumerate(d['requests']):
        a=[];active=[];t=x['tick']
        for z in d['approvals']:
            if any(x[k]!=z[k] for k in ['subject','action','scope','request']):continue
            s='future' if t<z['issued'] else 'revoked' if any(v<=t for v in rev[z['id']]) else 'expired' if t>=z['expires'] else 'active'
            a.append(dict(id=z['id'],status=s))
            if s=='active':active.append(z['id'])
        rows.append(dict(ordinal=i,matching_evidence=a,active=active))
    return dict(requests=rows)
def event(t,k,id,a=None,e=None):return dict(tick=t,kind=k,id=id,amounts=a,expires=e)
def budget(d):
    b=d['budget'];state={};out=[]
    def expire(t):
        z=sorted(k for k,v in state.items() if v['state']=='reserved' and v['expires']<=t)
        for k in z:state[k]['state']='expired'
        return z
    def totals(kind):return [sum(v['amounts'][i] for v in state.values() if v['state']==kind) for i in range(len(b))]
    def remaining():return [z-a-c for z,a,c in zip(b,totals('reserved'),totals('commit'))]
    for i,x in enumerate(d['events']):
        expired=expire(x['tick']);id=x['id'];k=x['kind'];s='accepted'
        if k=='reserve':
            if id in state:s='duplicate_id'
            elif any(v>left for v,left in zip(x['amounts'],remaining())):s='over_budget'
            else:state[id]=dict(state='reserved',amounts=x['amounts'],expires=x['expires'])
        elif id not in state or state[id]['state']!='reserved':s='not_reserved'
        else:state[id]['state']=k
        out.append(dict(ordinal=i,status=s,expired=expired,remaining=remaining()))
    z=expire(d['horizon']);return dict(events=out,horizon_expired=z,remaining=remaining(),spent=totals('commit'),held=totals('reserved'))
def grant(id,p,a,r,f,t):return {'id':id,'parent':p,'actions':a,'resources':r,'from':f,'to':t}
def delegation(d):
    a={x['id']:x for x in d['grants']};rows=[]
    for id in a:
        path=[];bad=[];x=id
        while x is not None:
            path.append(x);c=a[x];p=c['parent']
            if p is not None:
                b=a[p];ac=sorted(set(c['actions'])-set(b['actions']));re=sorted(set(c['resources'])-set(b['resources']));ex=c['from']<b['from'] or c['to']>b['to']
                if ac or re or ex:bad.append(dict(child=x,parent=p,extra_actions=ac,extra_resources=re,interval_expands=ex))
            x=p
        rows.append(dict(id=id,path=path,attenuated=not bad,violations=bad))
    return dict(grants=rows)
def fact(k,v):return dict(key=k,value=v)
def obligation(d):
    ob={x['decision']:x for x in d['obligations']};rows=[]
    for x in d['cases']:
        f={z['key']:z['value'] for z in x['facts']};v=ob.get(x['decision']);missing=[];bad=[]
        if v:
            for k,expected in [(k,True) for k in v['required']]+[(k,False) for k in v['prohibited']]:
                if f.get(k) is None:missing.append(k)
                elif f[k]!=expected:bad.append(k)
        s='undeclared' if v is None else 'contradicted' if bad else 'incomplete' if missing else 'satisfied'
        rows.append(dict(id=x['id'],status=s,missing=sorted(missing),contradicted=sorted(bad)))
    return dict(cases=rows)
FNS=[shadow,diff,priority,equivalent,override,roles,review,approval,budget,delegation,obligation]
CASES=[case('a','x','1'),case('b','x','2'),case('c','y','1'),case('d','y','2')]
RULES=[rule([['x'],['1']],'accept'),rule([['x'],['2']],'review'),rule([['x'],None],'reject'),rule([['z'],None],'accept')]
FIX=[
 dict(cases=CASES,rules=RULES,default='reject'),
 dict(cases=CASES,before=RULES,after=[rule([['x'],None],'review')],before_default='reject',after_default='reject'),
 dict(cases=CASES,rules=[rule([['x'],None],'accept',1),rule([None,['1']],'reject',1),rule([None,None],'review',2)],default='reject'),
 dict(cases=CASES,rules=RULES,default='reject'),
 dict(cases=[dict(CASES[0],baseline='accept',requirement='prohibited'),dict(CASES[1],baseline='accept',requirement='preserve'),dict(CASES[2],baseline='review',requirement='prohibited')],overrides=[dict(when=[None,['1']],cost=2),dict(when=[['x'],None],cost=1),dict(when=[['y'],None],cost=1)]),
 dict(roles=[role('base',[],['read']),role('edit',['base'],['write']),role('review',['base'],['approve'])],subjects=[dict(id='a',roles=['edit','review']),dict(id='b',roles=['base'])],conflicts=[pair('approve','write')]),
 dict(slots=[dict(id='one',eligible=['a','b']),dict(id='two',eligible=['b','c']),dict(id='three',eligible=['a','c'])],evidence=['c','b','a'],conflicts=[pair('a','c')]),
 dict(approvals=[dict(pin(),id='x',issued=0,expires=5),dict(pin(r='other'),id='y',issued=0,expires=9)],revocations=[dict(approval='x',tick=3)],requests=[dict(pin(),tick=t) for t in [-1,2,3,6]]),
 dict(budget=[5,4],events=[event(0,'reserve','x',[3,2],3),event(1,'reserve','y',[3,1],5),event(2,'commit','x'),event(3,'reserve','y',[2,2],4),event(4,'release','y')],horizon=5),
 dict(grants=[grant('r',None,['a','b'],['x'],0,10),grant('c','r',['a'],['x','y'],1,9),grant('d','c',['a'],['x'],2,8)]),
 dict(cases=[dict(id='x',decision='accept',facts=[fact('a',True),fact('b',None)]),dict(id='y',decision='accept',facts=[fact('a',False),fact('b',True)]),dict(id='z',decision='review',facts=[])],obligations=[dict(decision='accept',required=['a'],prohibited=['b'])])]
def generated():
    r=random.Random(117);ds=['accept','review','reject']
    for j in range(10):
        rules=[rule([r.choice([None,['x'],['y']]),r.choice([None,['1'],['2']])],r.choice(ds)) for _ in range(j%5)]
        yield 0,dict(cases=CASES,rules=rules,default=ds[j%3])
        yield 1,dict(cases=CASES,before=RULES,after=rules,before_default='reject',after_default=ds[j%3])
        yield 2,dict(cases=CASES,rules=[dict(z,priority=r.randrange(3)) for z in rules],default='review')
        yield 3,dict(cases=CASES,rules=rules,default='reject')
        yield 4,dict(cases=[dict(z,baseline=r.choice(ds),requirement=r.choice(['prohibited','preserve','unconstrained'])) for z in CASES],overrides=[dict(when=z['when'],cost=r.randrange(3)) for z in rules])
        yield 5,dict(FIX[5],subjects=[dict(id='x',roles=['edit','review'] if j%2 else ['base'])])
        yield 6,dict(FIX[6],evidence=['a','b','c'],conflicts=[pair('a','c')] if j%2 else [])
        yield 7,dict(FIX[7],requests=[dict(pin(),tick=j-2)])
        yield 8,dict(budget=[5,4],events=[event(0,'reserve','x',[j%5+1,1],3),event(j%5,'commit','x')],horizon=5)
        yield 9,dict(grants=[grant('r',None,['a','b'],['x'],0,10),grant('c','r',['a'],['x','y'] if j%2 else ['x'],1,9)])
        yield 10,dict(FIX[10],cases=[dict(id='x',decision=ds[j%3],facts=[fact('a',r.choice([None,True,False])),fact('b',r.choice([None,True,False]))])])
    yield 0,dict(cases=CASES,rules=[rule([['x'],None],'accept'),rule([['y'],None],'review'),rule([None,None],'reject')],default='reject')
    yield 6,dict(slots=[],evidence=[],conflicts=[])
    yield 7,dict(FIX[7],requests=[dict(pin(r='unknown'),tick=2)])
    yield 8,dict(budget=[2],events=[event(0,'reserve','a',[1],1)],horizon=1)
    yield 9,dict(grants=[])
def refusals():
    c=[dict(rules=[rule([None],'accept')]),dict(before_default='other'),dict(rules=[rule([None,None],'other',0)]),dict(default='other'),dict(overrides=[dict(when=[None],cost=1)]),dict(roles=[role('a',['a'],[])]),dict(conflicts=[pair('a','unknown')]),dict(revocations=[dict(approval='x',tick=-1)]),dict(events=[event(0,'reserve','x',[0,0],2)]),dict(grants=[grant('a','a',[],[],0,1)]),dict(obligations=[dict(decision='accept',required=['x'],prohibited=['x'])])]
    return [(i,dict(FIX[i],**x)) for i,x in enumerate(c)]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['shadow']['rules'][2]['cover_certificate']==[0,1]
    assert len(expected['diff']['changes'])==1
    assert expected['priority']['ambiguous_cases']==1
    assert expected['equivalent']['selected']==[0,1]
    assert expected['override']['selected']==[0] and expected['override']['cost']==2
    assert expected['roles']['subjects'][0]['conflicts'][0]['right_path']==['edit']
    assert expected['review']['matched']==2 and not expected['review']['complete']
    assert expected['approval']['requests'][1]['active']==['x'] and expected['approval']['requests'][2]['active']==[]
    assert expected['budget']['spent']==[3,2] and expected['budget']['horizon_expired']==[]
    assert expected['delegation']['grants'][2]['attenuated'] is False
    assert expected['obligation']['cases'][0]['status']=='incomplete'
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite governance models: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='policy117-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='policy117_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula policy117_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
