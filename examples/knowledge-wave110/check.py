"""Independent finite declared relational facts; no real identities or claims."""
from pathlib import Path
from itertools import combinations,product
from collections import defaultdict
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('schema','records.audit_declared_relation_type_cardinality',dict(entities='records',triples='records',schema='records'),'k110Schema'),
('path','records.join_ordered_labeled_relation_paths',dict(triples='records',starts='array',path='records'),'k110Path'),
('closure','records.derive_declared_binary_relation_closure',dict(triples='records',rules='records'),'k110Closure'),
('equal','records.rewrite_declared_entity_equivalence_triples',dict(triples='records',equal='records',different='records'),'k110Equal'),
('types','records.audit_declared_subclass_disjoint_type_closure',dict(types='records',subclasses='records',disjoint='records'),'k110Types'),
('temporal','records.audit_temporal_exclusive_relation_fact_conflicts_int',dict(facts='records',exclusive_predicates='array'),'k110Temporal'),
('supports','records.enumerate_minimal_relation_fact_supports',dict(triples='records',rules='records',target='object'),'k110Supports'),
('core','records.find_deletion_minimal_relation_inconsistency_core',dict(triples='records',rules='records',forbidden='records'),'k110Core'),
('repair','records.minimum_relation_fact_deletion_repair',dict(triples='records',rules='records',forbidden='records'),'k110Repair'),
('join','records.join_conjunctive_relation_patterns',dict(triples='records',patterns='records'),'k110Join'),
('homo','records.find_conjunctive_pattern_homomorphism',dict(source='records',target='records'),'k110Homomorphism')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def triple(s,p,o):return dict(subject=s,predicate=p,object=o)
def tup(t):return t['subject'],t['predicate'],t['object']
def schema(d):
    types={r['id']:set(r['types']) for r in d['entities']};rules={r['predicate']:r for r in d['schema']};violations=[];rows=[]
    for i,t in enumerate(d['triples']):
        a,p,b=tup(t);r=rules.get(p)
        if r is None:violations.append(dict(ordinal=i,reason='undeclared_predicate'));continue
        if a not in types:violations.append(dict(ordinal=i,reason='missing_subject'))
        elif r['domain'] not in types[a]:violations.append(dict(ordinal=i,reason='domain'))
        if b not in types:violations.append(dict(ordinal=i,reason='missing_object'))
        elif r['range'] not in types[b]:violations.append(dict(ordinal=i,reason='range'))
    for id,t in sorted(types.items()):
        for p,r in sorted(rules.items()):
            if r['domain'] not in t:continue
            n=sum(x['subject']==id and x['predicate']==p for x in d['triples']);rows.append(dict(entity=id,predicate=p,count=n,valid=r['min_out']<=n<=r['max_out']))
    return dict(valid=not violations and all(r['valid'] for r in rows),triple_violations=violations,cardinalities=rows)
def path(d):
    ts=d['triples'];out=[]
    for start in sorted(d['starts']):
        # Enumerate full tuple of input fact indexes independently.
        for w in product(range(len(ts)),repeat=len(d['path'])):
            nodes=[start]
            for j,r in zip(w,d['path']):
                a,p,b=tup(ts[j])
                if r['reverse']:a,b=b,a
                if nodes[-1]!=a or p!=r['predicate']:break
                nodes.append(b)
            if len(nodes)==len(w)+1:out.append(dict(nodes=nodes,triples=list(w)))
    return dict(paths=out)
def closure_map(base,rules):
    known={tup(t):dict(round=0,rule=None,premises=[]) for t in base};round=0
    while True:
        round+=1;choices=defaultdict(list);old=sorted(known)
        for r in rules:
            for a in old:
                if a[1]!=r['left']:continue
                if r['kind']=='copy':choices[(a[0],r['output'],a[2])].append((r['id'],(a,)))
                elif r['kind']=='inverse':choices[(a[2],r['output'],a[0])].append((r['id'],(a,)))
                else:
                    for b in old:
                        if b[1]==r['right'] and a[2]==b[0]:choices[(a[0],r['output'],b[2])].append((r['id'],(a,b)))
        new={}
        for t,z in choices.items():
            if t not in known:
                r,p=min(z);new[t]=dict(round=round,rule=r,premises=[triple(*a) for a in p])
        if not new:return known
        known.update(new)
def closure(d):return dict(facts=[dict(triple=triple(*t),**p) for t,p in sorted(closure_map(d['triples'],d['rules']).items())])
def equal(d):
    labels={x for t in d['triples'] for x in (t['subject'],t['object'])}|{x for p in d['equal']+d['different'] for x in p.values()}
    # Independent fixed-point connected components, not union-find.
    groups=[{x} for x in labels]
    for p in d['equal']:
        a,b=(next(g for g in groups if p[k] in g) for k in ('left','right'))
        if a is not b:groups=[g for g in groups if g is not a and g is not b]+[a|b]
    mapping={x:min(g) for g in groups for x in g};classes=[dict(representative=min(g),members=sorted(g)) for g in sorted(groups,key=min)]
    conflicts=[dict(left=min(p.values()),right=max(p.values())) for p in d['different'] if mapping[p['left']]==mapping[p['right']]]
    facts=defaultdict(list)
    for i,t in enumerate(d['triples']):
        a,p,b=tup(t);facts[mapping[a],p,mapping[b]].append(i)
    return dict(consistent=not conflicts,classes=classes,conflicts=conflicts,triples=[dict(triple=triple(*t),base_ordinals=v) for t,v in sorted(facts.items())])
def types(d):
    types=defaultdict(set)
    for x in d['types']:types[x['entity']].add(x['type'])
    edges=[(r['child'],r['parent']) for r in d['subclasses']];out=[];viol=[]
    for id,initial in sorted(types.items()):
        # Enumerate simple inheritance path layers then retain first lexical shortest.
        paths={}
        q=[[t] for t in sorted(initial)]
        while q:
            nq=[]
            for p in q:
                if p[-1] in paths:continue
                paths[p[-1]]=p
                nq.extend(p+[b] for a,b in sorted(edges) if a==p[-1] and b not in p)
            q=nq
        out.append(dict(entity=id,types=[dict(type=t,path=p) for t,p in sorted(paths.items())]))
        for r in d['disjoint']:
            a,b=sorted(r.values())
            if a in paths and b in paths:viol.append(dict(entity=id,left=a,right=b,left_path=paths[a],right_path=paths[b]))
    return dict(consistent=not viol,entities=out,violations=viol)
def temporal(d):
    out=[]
    for i,j in combinations(range(len(d['facts'])),2):
        a,b=d['facts'][i],d['facts'][j]
        if a['predicate'] not in d['exclusive_predicates'] or a['predicate']!=b['predicate'] or a['subject']!=b['subject'] or a['object']==b['object']:continue
        lo,hi=max(a['start'],b['start']),min(a['end'],b['end'])
        if lo<hi:out.append(dict(left=i,right=j,start=lo,end=hi,left_source=a['source'],right_source=b['source']))
    return dict(consistent=not out,conflicts=out)
def supports(d):
    n=len(d['triples']);good=[]
    for k in range(n+1):
        for ids in combinations(range(n),k):
            if tup(d['target']) in closure_map([d['triples'][j] for j in ids],d['rules']):good.append(frozenset(ids))
    minimal=[x for x in good if not any(y<x for y in good)];minimal.sort(key=lambda x:(len(x),sum(1<<i for i in x)))
    return dict(found=bool(minimal),supports=[sorted(x) for x in minimal])
def violated(d,ids):
    known=closure_map([d['triples'][i] for i in sorted(ids)],d['rules'])
    return [triple(*t) for t in sorted({tup(f) for f in d['forbidden']} & known.keys())]
def core(d):
    ids=set(range(len(d['triples'])))
    if not violated(d,ids):return dict(consistent=True,core=[],violated=[])
    for i in sorted(ids):
        if violated(d,ids-{i}):ids.remove(i)
    assert all(not violated(d,ids-{i}) for i in ids)
    return dict(consistent=False,core=sorted(ids),violated=violated(d,ids))
def repair(d):
    all=set(range(len(d['triples'])))
    for k in range(len(all)+1):
        z=[]
        for remove in combinations(sorted(all),k):
            if not violated(d,all-set(remove)):z.append(remove)
        if z:
            r=min(z,key=lambda x:sum(1<<i for i in x));return dict(removed=list(r),retained=sorted(all-set(r)),deletion_count=k)
def V(x):return dict(var=x)
def C(x):return dict(const=x)
def patt(a,p,b):return triple(a,p,b)
def join(d):
    out=[]
    for ids in product(range(len(d['triples'])),repeat=len(d['patterns'])):
        assignments={};ok=True
        for i,p in zip(ids,d['patterns']):
            t=d['triples'][i]
            if t['predicate']!=p['predicate']:ok=False;break
            for k in ('subject','object'):
                term=p[k];v=t[k]
                if 'const'in term:ok=ok and term['const']==v
                elif term['var'] in assignments:ok=ok and assignments[term['var']]==v
                else:assignments[term['var']]=v
        if ok:out.append(dict(bindings=assignments,triple_ordinals=list(ids)))
    return dict(matches=out)
def homo(d):
    for ids in product(range(len(d['target'])),repeat=len(d['source'])):
        mapping={};ok=True
        for i,p in zip(ids,d['source']):
            t=d['target'][i]
            if t['predicate']!=p['predicate']:ok=False;break
            for k in ('subject','object'):
                a,b=p[k],t[k]
                if 'const'in a:ok=ok and a==b
                elif a['var'] in mapping:ok=ok and mapping[a['var']]==b
                else:mapping[a['var']]=b
        if ok:return dict(found=True,mapping=mapping,target_patterns=list(ids))
    return dict(found=False,mapping=None,target_patterns=None)
FNS=[schema,path,closure,equal,types,temporal,supports,core,repair,join,homo]
def rule(id,k,l,r,o):return dict(id=id,kind=k,left=l,right=r,output=o)
T=[triple('a','p','b'),triple('b','p','c'),triple('a','p','c'),triple('c','q','d')]
R=[rule('trans','compose','p','p','p'),rule('inv','inverse','p','','back'),rule('link','compose','p','q','r')]
def f(s,p,o,a,b,z):return dict(triple(s,p,o),start=a,end=b,source=z)
def pair(a,b):return dict(left=a,right=b)
FIX=[
 dict(entities=[dict(id='a',types=['A']),dict(id='b',types=['B']),dict(id='c',types=['A'])],triples=T,schema=[dict(predicate='p',domain='A',range='B',min_out=1,max_out=1)]),
 dict(triples=T,starts=['a'],path=[dict(predicate='p',reverse=False),dict(predicate='q',reverse=False)]),
 dict(triples=T,rules=R),dict(triples=T,equal=[pair('a','b'),pair('b','c')],different=[pair('a','c'),pair('a','d')]),
 dict(types=[dict(entity='x',type='Child'),dict(entity='x',type='Other')],subclasses=[dict(child='Child',parent='Parent'),dict(child='Parent',parent='Top')],disjoint=[pair('Top','Other')]),
 dict(facts=[f('a','status','x',0,3,'one'),f('a','status','y',2,5,'two'),f('a','status','z',5,6,'three'),f('a','status','x',1,4,'same')],exclusive_predicates=['status']),
 dict(triples=T,rules=R,target=triple('a','r','d')),
 dict(triples=T,rules=R,forbidden=[triple('a','r','d'),triple('c','back','a')]),
 dict(triples=T,rules=R,forbidden=[triple('a','r','d'),triple('c','back','a')]),
 dict(triples=T,patterns=[patt(V('x'),'p',V('y')),patt(V('y'),'q',V('z'))]),
 dict(source=[patt(V('x'),'p',V('y')),patt(V('y'),'q',C('d'))],target=[patt(C('a'),'p',V('u')),patt(V('u'),'q',C('d')),patt(V('z'),'p',V('z'))])
]
def generated():
    r=random.Random(110)
    for j in range(10):
        t=[triple(a,p,b) for a,p,b in product(['a','b','c'],['p','q'],['a','b','c']) if r.randrange(4)==0][:5]
        rules=[rule('trans','compose','p','p','p'),rule('inv','inverse','p','','q')]
        yield 0,dict(entities=[dict(id=a,types=['A'] if a!='b' else ['B']) for a in ['a','b','c']],triples=t,schema=[dict(predicate='p',domain='A',range='B',min_out=0,max_out=j%3)])
        yield 1,dict(triples=t,starts=['a','b'],path=[dict(predicate='p',reverse=bool(j%2)),dict(predicate='q',reverse=False)])
        yield 2,dict(triples=t,rules=rules)
        yield 3,dict(triples=t,equal=[pair('a','b')] if j%2 else [],different=[pair('a','b')])
        yield 4,dict(types=[dict(entity='x',type='A')],subclasses=[dict(child='A',parent='B'),dict(child='B',parent='A')] if j%2 else [dict(child='A',parent='B')],disjoint=[pair('A','B')])
        yield 5,dict(facts=[f('a','p','b',0,2,'x'),f('a','p','c',j%3,j%3+1,'y')],exclusive_predicates=['p'])
        yield 6,dict(triples=t,rules=rules,target=triple('a','p','c'))
        yield 7,dict(triples=t,rules=rules,forbidden=[triple('a','p','c')])
        yield 8,dict(triples=t,rules=rules,forbidden=[triple('a','p','c')])
        yield 9,dict(triples=t,patterns=[patt(V('x'),'p',V('x'))] if j%2 else [patt(V('x'),'p',V('y')),patt(V('y'),'q',V('z'))])
        yield 10,dict(source=[patt(V('x'),'p',V('x'))] if j%2 else [patt(C('a'),'p',V('x'))],target=[patt(V('u'),'p',V('u')),patt(C('a'),'p',V('v'))])
    yield 2,dict(triples=[triple('a','p','b'),triple('b','p','c'),triple('c','p','d')],rules=[rule('trans','compose','p','p','p')])
    yield 6,dict(triples=[],rules=R,target=triple('a','r','d'))
    yield 8,dict(triples=[],rules=R,forbidden=[triple('a','r','d')])
    yield 9,dict(triples=[triple('x','p','x'),triple('x','p','y')],patterns=[patt(V('a'),'p',V('a'))])
    yield 10,dict(source=[patt(C('a'),'p',V('x'))],target=[patt(V('a'),'p',V('x'))])
def refusals():
    return [
        (0,dict(entities=[dict(id='a',types=['A']),dict(id='a',types=['B'])],triples=[],schema=FIX[0]['schema'])),
        (1,dict(triples=T,starts=['a'],path=[])),
        (2,dict(triples=T,rules=[rule('x','inverse','p','q','r')])),
        (3,dict(triples=T,equal=[pair('a','b'),pair('b','a')],different=[])),
        (4,dict(types=[],subclasses=[],disjoint=[pair('A','A')])),
        (5,dict(facts=[f('a','p','b',2,1,'s')],exclusive_predicates=['p'])),
        (6,dict(triples=T+T,rules=R,target=triple('a','r','d'))),
        (7,dict(triples=T,rules=R,forbidden=[])),
        (8,dict(triples=[triple(str(i),'p','a') for i in range(13)],rules=R,forbidden=[triple('a','p','b')])),
        (9,dict(triples=T,patterns=[patt({'var':'x','const':'a'},'p',V('y'))])),
        (10,dict(source=[],target=FIX[10]['target']))
    ]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['path']['paths']==[dict(nodes=['a','c','d'],triples=[2,3])]
    assert expected['supports']['supports']==[[2,3],[0,1,3]] and expected['core']['core']==[2]
    assert expected['repair']['removed']==[0,2] and expected['repair']['deletion_count']==2
    assert expected['equal']['conflicts']==[pair('a','c')] and expected['types']['violations'][0]['right_path']==['Child','Parent','Top']
    assert len(expected['temporal']['conflicts'])==2 and len(expected['join']['matches'])==2
    assert expected['homo']['mapping']=={'x':C('a'),'y':V('u')}
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite declared relation references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='knowledge110-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='knowledge_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula knowledge_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
