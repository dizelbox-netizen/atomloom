"""Independent finite abstract typed-program references; no actual execution."""
from pathlib import Path
from itertools import combinations,product
from functools import lru_cache
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('unify','logic.unify_first_order_type_terms',dict(left='object',right='object'),'s107Unify'),
('anti','logic.anti_unify_ground_type_terms',dict(left='object',right='object'),'s107Anti'),
('closure','logic.derive_typed_signature_closure',dict(signatures='records',sources='array'),'s107Closure'),
('tree','optimization.minimum_typed_expression_tree_cost_int',dict(signatures='records',sources='array',target='string',max_nodes='int64'),'s107Tree'),
('shared','optimization.minimum_shared_typed_construction_cost_int',dict(signatures='records',sources='array',targets='array'),'s107Shared'),
('sources','optimization.minimum_typed_source_addition_cost_int',dict(signatures='records',sources='array',targets='array',candidates='records'),'s107Sources'),
('count','logic.count_typed_expression_trees_by_size',dict(signatures='records',sources='array',target='string',max_nodes='int64'),'s107Count'),
('mutation','logic.enumerate_typed_node_rebinding_mutations',dict(signatures='records',plan='object',step='int64'),'s107Mutation'),
('cut','logic.inspect_typed_subgraph_cut_interface',dict(signatures='records',plan='object',selected='array'),'s107Cut'),
('share','logic.share_identical_typed_expression_nodes',dict(signatures='records',plan='object'),'s107Share'),
('portfolio','optimization.maximum_diverse_scenario_candidate_portfolio_int',dict(candidates='records',count='int64',minimum_distance='int64'),'s107Portfolio')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def wire(x):return json.dumps(x,sort_keys=True,separators=(',',':'))
def V(v):return dict(var=v)
def T(t,*a):return dict(type=t,args=list(a))
def apply(term,subst):
    if 'var' in term:return apply(subst[term['var']],subst) if term['var'] in subst else term
    return T(term['type'],*(apply(x,subst) for x in term['args']))
def vars_of(t):
    if 'var' in t:return {t['var']}
    return set().union(*(vars_of(x) for x in t['args']))
def unify(d):
    # Eager equation rewriting, unlike production lazy dereference DAG.
    equations=[(d['left'],d['right'])];subst={}
    def fail(reason):return dict(unifiable=False,reason=reason,substitution=None,unified=None)
    while equations:
        a,b=equations.pop(0)
        if 'var'in a or 'var'in b:
            if 'var' not in a:a,b=b,a
            x=a['var']
            if a==b:continue
            if x in vars_of(b):return fail('occurs')
            step={x:b};subst={k:apply(v,step) for k,v in subst.items()};subst[x]=b
            equations=[(apply(u,step),apply(v,step)) for u,v in equations]
        elif a['type']!=b['type'] or len(a['args'])!=len(b['args']):return fail('constructor_mismatch')
        else:equations=list(zip(a['args'],b['args']))+equations
    return dict(unifiable=True,reason=None,substitution=subst,unified=apply(d['left'],subst))
def anti(d):
    pairs=[];left={};right={}
    def f(a,b):
        if a['type']==b['type'] and len(a['args'])==len(b['args']):return T(a['type'],*(f(x,y) for x,y in zip(a['args'],b['args'])))
        pair=(a,b)
        if pair not in pairs:
            k='G'+str(len(pairs));pairs.append(pair);left[k]=a;right[k]=b
        return V('G'+str(pairs.index(pair)))
    g=f(d['left'],d['right']);assert apply(g,left)==d['left'] and apply(g,right)==d['right']
    return dict(general=g,left_substitution=left,right_substitution=right)
def closure(d):
    ops=d['signatures'];types=set(d['sources'])|{s for x in ops for s in x['inputs']+[x['output']]};depth={s:0 for s in d['sources']};w={};t=0
    while True:
        t+=1;new={s:min(x['id'] for x in ops if x['output']==s and set(x['inputs'])<=depth.keys()) for s in types-depth.keys() if any(x['output']==s and set(x['inputs'])<=depth.keys() for x in ops)}
        if not new:break
        depth.update({s:t for s in new});w.update(new)
    return dict(reachable=[dict(type=s,round=depth[s],operation=w.get(s)) for s in sorted(depth)],unreachable=sorted(types-depth.keys()))
def expression_enumerator(d):
    src=set(d['sources']);ops=d['signatures'];n=d['max_nodes']
    @lru_cache(None)
    def expressions(t,k):
        out=[]
        if k==1 and t in src:out.append((0,dict(source=t)))
        for op in ops:
            if op['output']!=t:continue
            m=len(op['inputs'])
            for sizes in product(range(1,k),repeat=m):
                if sum(sizes)!=k-1:continue
                for args in product(*(expressions(u,v) for u,v in zip(op['inputs'],sizes))):
                    out.append((op['cost']+sum(x[0] for x in args),dict(operation=op['id'],arguments=[x[1] for x in args])))
        return tuple(out)
    return [expressions(d['target'],k) for k in range(1,n+1)]
def tree(d):
    groups=expression_enumerator(d);z=[(c,i+1,wire(t),t) for i,g in enumerate(groups) for c,t in g]
    if not z:return dict(found=False,cost=None,node_count=None,tree=None)
    c,n,_,t=min(z,key=lambda x:x[:3]);return dict(found=True,cost=c,node_count=n,tree=t)
def count(d):return dict(counts=[str(len(g)) for g in expression_enumerator(d)])
def shared(d):
    ops=d['signatures'];target=set(d['targets']);z=[]
    def rec(known,cost,ids):
        if target<=known:z.append((cost,len(ids),ids,sorted(known)));return
        for o in ops:
            if o['output'] not in known and set(o['inputs'])<=known:rec(known|{o['output']},cost+o['cost'],ids+[o['id']])
    rec(set(d['sources']),0,[])
    if not z:return dict(found=False,cost=None,operations=None,available=None)
    c,_,ids,k=min(z);return dict(found=True,cost=c,operations=ids,available=k)
def sources(d):
    z=[];target=set(d['targets']);c=d['candidates']
    for k in range(len(c)+1):
        for group in combinations(c,k):
            add=sorted(x['type'] for x in group);known=set(d['sources'])|set(add)
            # Direct independent closure fixed point on declared hyperedges.
            old=None
            while old!=known:
                old=set(known);known|={o['output'] for o in d['signatures'] if set(o['inputs'])<=known}
            if target<=known:z.append((sum(x['cost'] for x in group),k,add,sorted(known)))
    if not z:return dict(found=False,cost=None,additions=None,available=None)
    c,_,a,k=min(z);return dict(found=True,cost=c,additions=a,available=k)
def plan_data(d):
    p=d['plan'];ops={x['id']:x for x in d['signatures']};types=p['inputs']+[ops[s['operation']]['output'] for s in p['steps']]
    return p,ops,types
def mutation(d):
    p,ops,types=plan_data(d);k=d['step'];old=p['steps'][k];o=ops[old['operation']];out=[]
    for id,x in sorted(ops.items()):
        if x['output']!=o['output']:continue
        for args in product(*([j for j,t in enumerate(types[:len(p['inputs'])+k]) if t==i] for i in x['inputs'])):
            a=dict(operation=id,args=list(args))
            if a!=old:out.append(dict(a,cost_delta=x['cost']-o['cost']))
    return dict(step=k,candidates=out)
def cut(d):
    p,ops,types=plan_data(d);base=len(p['inputs']);sel={i+base for i in d['selected']}
    inputs=[];outputs=[];reentry=False
    consumers={k:[dict(step=i,port=j) for i,s in enumerate(p['steps']) for j,n in enumerate(s['args']) if n==k] for k in range(len(types))}
    for k,t in enumerate(types):
        if k not in sel:
            u=[x for x in consumers[k] if base+x['step'] in sel]
            if u:inputs.append(dict(node=k,type=t,consumers=u))
        else:
            u=[x for x in consumers[k] if base+x['step'] not in sel];o=[j for j,x in enumerate(p['outputs']) if x==k]
            if u or o:outputs.append(dict(node=k,type=t,consumers=u,output_positions=o))
            q=[base+x['step'] for x in u];seen=set()
            while q:
                v=q.pop()
                if v in sel:reentry=True;break
                if v in seen:continue
                seen.add(v);q.extend(base+x['step'] for x in consumers[v])
    return dict(inputs=inputs,outputs=outputs,nonconvex_reentry=reentry,selected_cost=sum(ops[p['steps'][i]['operation']]['cost'] for i in d['selected']))
def share(d):
    p,ops,types=plan_data(d);base=len(p['inputs']);expr=[('input',i) for i in range(base)];canon={x:i for i,x in enumerate(expr)};mapping=list(range(base));out=[];before=after=0
    for s in p['steps']:
        id=s['operation'];a=s['args'];v=(id,tuple(expr[k] for k in a));expr.append(v);before+=ops[id]['cost']
        if v not in canon:canon[v]=base+len(out);out.append(dict(operation=id,args=[mapping[k] for k in a]));after+=ops[id]['cost']
        mapping.append(canon[v])
    return dict(inputs=p['inputs'],steps=out,outputs=[mapping[k] for k in p['outputs']],old_to_new=mapping,before_cost=before,after_cost=after)
def portfolio(d):
    z=[]
    for group in combinations(d['candidates'],d['count']):
        distances=[len(set(a['operations'])^set(b['operations'])) for a,b in combinations(group,2)]
        if any(x<d['minimum_distance'] for x in distances):continue
        best=[max(x) for x in zip(*(c['scores'] for c in group))];ids=sorted(c['id'] for c in group)
        z.append((-min(best),-sum(best),ids,best,min(distances) if distances else None))
    if not z:return dict(found=False,selected=None,scenario_best=None,worst_score=None,sum_score=None,minimum_pair_distance=None)
    w,t,ids,best,dist=min(z,key=lambda x:x[:3]);return dict(found=True,selected=ids,scenario_best=best,worst_score=-w,sum_score=-t,minimum_pair_distance=dist)
FNS=[unify,anti,closure,tree,shared,sources,count,mutation,cut,share,portfolio]
def sig(id,ins,out,cost):return dict(id=id,inputs=ins,output=out,cost=cost)
S=[sig('a',['Raw'],'A',3),sig('b',['Raw'],'B',4),sig('combine',['A','A'],'C',1),sig('alt',['A','B'],'C',0),sig('fromC',['C'],'D',2),sig('const',[],'Z',5),sig('cycle',['E'],'E',0)]
P=dict(inputs=['Raw','Raw'],steps=[dict(operation='a',args=[0]),dict(operation='a',args=[0]),dict(operation='b',args=[1]),dict(operation='combine',args=[2,3]),dict(operation='fromC',args=[5])],outputs=[2,3,6])
def cand(id,ops,scores):return dict(id=id,operations=ops,scores=scores)
FIX=[
 dict(left=T('Pair',V('X'),T('List',V('Y'))),right=T('Pair',T('Int'),T('List',V('X')))),
 dict(left=T('Pair',T('Int'),T('Int')),right=T('Pair',T('Text'),T('Text'))),
 dict(signatures=S,sources=['Raw']),dict(signatures=S,sources=['Raw'],target='C',max_nodes=5),
 dict(signatures=S,sources=['Raw'],targets=['C','D']),dict(signatures=S,sources=[],targets=['D','E'],candidates=[dict(type='Raw',cost=2),dict(type='A',cost=4),dict(type='E',cost=1)]),
 dict(signatures=S,sources=['Raw'],target='C',max_nodes=7),dict(signatures=S,plan=P,step=3),
 dict(signatures=S,plan=P,selected=[0,4]),dict(signatures=S,plan=P),
 dict(candidates=[cand('a',['x','y'],[9,1,2]),cand('b',['y','z'],[1,8,3]),cand('c',['x'],[3,2,9]),cand('d',['x','y'],[8,8,8])],count=2,minimum_distance=2)
]
def generated():
    rng=random.Random(107)
    for j in range(10):
        yield 0,dict(left=T('Pair',V('X'),T('Int') if j%2 else V('X')),right=T('Pair',T('Int'),T('Int') if j%3 else T('Text')))
        yield 1,dict(left=T('Pair',T('A'),T('A') if j%2 else T('B')),right=T('Pair',T('C'),T('C')))
        sigs=[sig('a',['R'],'A',rng.randrange(4)),sig('b',['R'],'B',rng.randrange(4)),sig('c',['A','B'],'C',rng.randrange(4)),sig('d',['A','A'],'C',rng.randrange(4))]
        yield 2,dict(signatures=sigs,sources=['R'] if j%2 else [])
        yield 3,dict(signatures=sigs,sources=['R'],target='C',max_nodes=5)
        yield 4,dict(signatures=sigs,sources=['R'],targets=['A','C'])
        yield 5,dict(signatures=sigs,sources=[],targets=['C'],candidates=[dict(type='R',cost=j%3),dict(type='A',cost=1),dict(type='B',cost=1)])
        yield 6,dict(signatures=sigs,sources=['R'],target='C',max_nodes=6)
        yield 7,dict(signatures=S,plan=P,step=j%5)
        yield 8,dict(signatures=S,plan=P,selected=[j%5])
        yield 9,dict(signatures=S,plan=dict(P,outputs=[j%2+2,6]))
        yield 10,dict(candidates=[cand(str(i),[chr(97+k) for k in range(3) if rng.randrange(2)],[rng.randrange(-2,5) for _ in range(3)]) for i in range(5)],count=2,minimum_distance=j%4)
    yield 0,dict(left=V('X'),right=T('Box',V('X')))
    yield 0,dict(left=T('Pair',V('X'),V('Y')),right=T('Pair',V('Y'),T('List',V('X'))))
    yield 3,dict(signatures=[sig('z',[],'A',1)],sources=[],target='A',max_nodes=1)
    yield 6,dict(signatures=[sig('const',[],'A',1),sig('pair',['A','A'],'A',2)],sources=['A'],target='A',max_nodes=7)
    yield 8,dict(signatures=S,plan=dict(P,outputs=[2,2,6]),selected=[0])
    yield 9,dict(signatures=S,plan=dict(P,outputs=[2,3,2]))
def refusals():
    return [
        (0,dict(left=dict(var='X',bad=True),right=T('A'))),
        (1,dict(left=V('X'),right=T('A'))),
        (2,dict(signatures=[sig('a',[],'A',1),sig('a',[],'B',1)],sources=[])),
        (3,dict(signatures=S,sources=['Raw'],target='C',max_nodes=17)),
        (4,dict(signatures=S,sources=['Raw'],targets=[])),
        (5,dict(signatures=S,sources=['Raw'],targets=['C'],candidates=[dict(type='Raw',cost=1)])),
        (6,dict(signatures=S,sources=['Raw'],target='C',max_nodes=21)),
        (7,dict(signatures=S,plan=P,step=9)),
        (8,dict(signatures=S,plan=P,selected=[0,0])),
        (9,dict(signatures=S,plan=dict(P,steps=[dict(operation='a',args=[2])]))),
        (10,dict(candidates=[cand('a',['x'],[1]),cand('a',['y'],[2])],count=1,minimum_distance=0))
    ]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['unify']['substitution']=={'X':T('Int'),'Y':T('Int')}
    assert expected['anti']['general']==T('Pair',V('G0'),V('G0')) and expected['closure']['unreachable']==['E']
    assert expected['tree']['cost']==7 and expected['shared']['cost']==6 and expected['sources']['additions']==['E','Raw']
    assert expected['count']['counts'][4]=='2' and len(expected['mutation']['candidates'])==5
    assert expected['cut']['nonconvex_reentry'] and expected['share']['before_cost']==13 and expected['share']['after_cost']==10
    assert expected['portfolio']['selected']==['b','d'] and expected['portfolio']['worst_score']==8
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==116
    print('Independent finite typed synthesis references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='synthesis107-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='synthesis_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula synthesis_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
