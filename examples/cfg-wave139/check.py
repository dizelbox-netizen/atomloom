import itertools,random,json,subprocess,sys,tempfile
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('frontier', 'logic.compute_cfg_iterated_dominance_frontier_phi_sites_int', {'graph': 'object', 'definitions': 'array'}, 'c139Frontier'), ('loops', 'logic.audit_cfg_natural_loop_backedge_regions_int', {'graph': 'object'}, 'c139Loops'), ('control', 'logic.compute_cfg_exit_control_dependence_int', {'graph': 'object', 'exit': 'int64'}, 'c139Control'), ('ssa', 'logic.audit_declared_ssa_definition_use_dominance_int', {'graph': 'object', 'variables': 'int64', 'definitions': 'array', 'uses': 'array'}, 'c139SSA'), ('sccp', 'logic.finite_ssa_sparse_conditional_constant_propagation_int', {'graph': 'object', 'domain': 'int64', 'definitions': 'array', 'branches': 'array'}, 'c139SCCP'), ('available', 'logic.analyze_cfg_available_expression_must_int', {'graph': 'object', 'expressions': 'int64', 'gen': 'array', 'kill': 'array'}, 'c139Available'), ('copies', 'logic.analyze_cfg_copy_equivalence_must_int', {'graph': 'object', 'variables': 'int64', 'assignments': 'array'}, 'c139CopyMust'), ('matched', 'logic.shortest_bounded_matched_call_return_path_int', {'nodes': 'int64', 'start': 'int64', 'goal': 'int64', 'max_stack': 'int64', 'edges': 'array'}, 'c139Matched'), ('andersen', 'logic.solve_declared_andersen_points_to_fixedpoint_int', {'variables': 'int64', 'objects': 'int64', 'constraints': 'array'}, 'c139Andersen'), ('allocation', 'optimization.minimum_cost_register_assignment_copy_coalescing_int', {'registers': 'int64', 'variables': 'array', 'interference': 'array', 'copies': 'array'}, 'c139RegisterCost'), ('interval', 'logic.finite_bounded_cfg_interval_fixpoint_int', {'graph': 'object', 'domain': 'array', 'initial': 'array', 'saturate': 'bool', 'transfers': 'array', 'guards': 'array'}, 'c139IntervalFlow')]
def graph(n=4,edges=None):return dict(nodes=n,entry=0,edges=edges if edges is not None else [[0,1],[0,2],[1,3],[2,3]])
def reach(g,start,blocked=(),reverse=False):
 todo=[start];seen=set(blocked);out=set()
 while todo:
  x=todo.pop()
  if x in seen:continue
  seen.add(x);out.add(x)
  todo.extend(a if reverse else b for a,b in g['edges'] if (b if reverse else a)==x)
 return out
def dominance(g,root,reverse=False,scope=None):
 scope=reach(g,root,reverse=reverse) if scope is None else scope
 return [set(x for x in scope if y not in reach(g,root,[x],reverse)) if y in scope else set() for y in range(g['nodes'])]
def frontier(d):
 g=d['graph'];r=reach(g,g['entry']);dm=dominance(g,g['entry'])
 fs=[{y for p,y in g['edges'] if x in dm[p] and not(x!=y and x in dm[y])} for x in range(g['nodes'])]
 ph=[]
 for defs in d['definitions']:
  possible=set()
  while True:
   new=possible.union(*(fs[x] for x in set(defs)|possible))
   if new==possible:break
   possible=new
  ph.append(sorted(possible))
 return dict(frontiers=list(map(sorted,fs)),phi_sites=ph,reachable=sorted(r))
def loops(d):
 g=d['graph'];r=reach(g,g['entry']);dm=dominance(g,g['entry']);ls=[];sets=[]
 for u,h in sorted(g['edges']):
  if h not in dm[u]:continue
  s={h}|(reach(g,u,[h],True)&r);sets.append(s);ls.append(dict(tail=u,header=h,members=sorted(s)))
 rel=[]
 for i,a in enumerate(sets):
  for j,b in enumerate(sets):
   if i<j and a&b:rel.append(dict(first=i,second=j,relation='equal' if a==b else 'first_inside' if a<b else 'second_inside' if b<a else 'overlap'))
 multi=[];remaining=set(r)
 while remaining:
  u=min(remaining);s=reach(g,u)&reach(g,u,reverse=True)&r;remaining-=s
  es={b for a,b in g['edges'] if a in r-s and b in s}|({g['entry']} & s)
  if len(es)>1:multi.append(dict(members=sorted(s),entries=sorted(es)))
 return dict(loops=ls,relations=rel,multi_entry_sccs=multi)
def control(d):
 g=d['graph'];pd=dominance(g,d['exit'],True,reach(g,g['entry']));rows=[]
 for u,v in sorted(g['edges']):
  if not pd[u]:continue
  s={w for w in pd[v] if w==u or w not in pd[u]}
  if s:rows.append(dict(branch=u,successor=v,dependent=sorted(s)))
 return dict(postdominators=list(map(sorted,pd)),edge_dependents=rows)
def ssa(d):
 dm=dominance(d['graph'],d['graph']['entry']);ds={v:(b,o) for v,b,o in d['definitions']};bad=[]
 for i,(v,b,o,p) in enumerate(d['uses']):
  at=b if p is None else p
  reason='undefined' if v not in ds else 'not_dominating' if ds[v][0] not in dm[at] else 'not_before_use' if p is None and ds[v][0]==b and ds[v][1]>=o else None
  if reason:bad.append(dict(use=i,reason=reason))
 return dict(valid=not bad,violations=bad)
def sccp(d):
 # Enumerate lattice products for small fixtures, choose least simultaneous
 # post-fixed solution, independently of worklist order. Values: None bottom,
 # -1 top, 0..domain-1 constants. Exact declared conservative TOP table rule.
 g=d['graph'];n=len(d['definitions']);dom=d['domain'];eds=sorted(tuple(x) for x in g['edges'])
 def le(a,b):return a is None or a==b or b==-1
 def join(xs):
  s=set(x for x in xs if x is not None)
  return None if not s else next(iter(s)) if len(s)==1 else -1
 sols=[]
 for val in itertools.product([None,*range(dom),-1],repeat=n):
  for mask in range(1<<len(eds)):
   active={e for j,e in enumerate(eds) if mask>>j&1};r={g['entry']}|{v for u,v in active}
   if any(u not in r for u,v in active):continue
   ok=True
   for i,q in enumerate(d['definitions']):
    if q['block'] not in r:continue
    av=[val[j] for j in q['args']]
    if q['kind']=='unknown':v=-1
    elif q['kind']=='phi':v=join(val[j] for p,j in zip(q['preds'],q['args']) if (p,q['block']) in active)
    elif None in av:v=None
    elif -1 in av:v=-1
    else:
     k=0
     for x in av:k=k*dom+x
     v=q['table'][k]
    if not le(v,val[i]):ok=False;break
   if not ok:continue
   for u in r:
    q=d['branches'][u];targets={v for a,v in eds if a==u}
    if q is not None:
     v=val[q[0]];targets=set() if v is None else targets if v==-1 else {q[1][v]}
    if any((u,v) not in active for v in targets):ok=False;break
   if ok:sols.append((val,active))
 # least relation and values: meet all solutions
 assert sols
 # use exact least witness among all post-fixed candidates
 val,act=next((v,a) for v,a in sols if all(a<=b and all(le(x,y) for x,y in zip(v,w)) for w,b in sols))
 return dict(values=['bottom' if x is None else 'top' if x==-1 else x for x in val],reachable=sorted({g['entry']}|{v for u,v in act}),executable_successors=[sorted(v for u,v in act if u==b) for b in range(g['nodes'])])
def concrete_paths(g,initial,transfer):
 # exact reachable states along all finite prefixes of finite abstract domain
 ends=[set() for _ in range(g['nodes'])]; starts=[set() for _ in ends];q=[(g['entry'],initial)]
 while q:
  b,s=q.pop()
  if s in starts[b]:continue
  starts[b].add(s);v=transfer(b,s);ends[b].add(v);q.extend((y,v) for x,y in g['edges'] if x==b)
 return starts,ends
def available(d):
 tr=lambda b,s:frozenset(d['gen'][b])|(s-frozenset(d['kill'][b]))
 a,b=concrete_paths(d['graph'],frozenset(),tr)
 wire=lambda xs:[sorted(set.intersection(*(set(s) for s in v))) if v else None for v in xs]
 return {'in':wire(a),'out':wire(b)}
def copies(d):
 n=d['variables']
 def tr(b,s):
  s=list(s)
  for x,y in d['assignments'][b]:
   s[x]=max(s)+1 if y is None else s[y]
  return tuple(s.index(x) for x in s)
 a,b=concrete_paths(d['graph'],tuple(range(n)),tr)
 def wire(xs):
  out=[]
  for vs in xs:
   if not vs:out.append(None);continue
   groups=[];done=set()
   for i in range(n):
    if i not in done:
     s={j for j in range(n) if all(v[i]==v[j] for v in vs)};groups.append(sorted(s));done|=s
   out.append(groups)
  return out
 return {'in':wire(a),'out':wire(b)}
def matched(d):
 # independent BFS by complete paths, bounded dedup per state.
 todo=[(d['start'],(),())];seen=set();esc=False
 while todo:
  u,s,path=todo.pop(0)
  if (u,s) in seen:continue
  seen.add((u,s))
  if u==d['goal'] and not s:return dict(status='bounded_witness',edges=list(path))
  for i,(a,b,k,t) in enumerate(d['edges']):
   if a!=u:continue
   if k==1:
    if len(s)==d['max_stack']:esc=True;continue
    ns=s+(t,)
   elif k==2:
    if not s or s[-1]!=t:continue
    ns=s[:-1]
   else:ns=s
   todo.append((b,ns,path+(i,)))
 return dict(status='unknown_stack_escape' if esc else 'no_balanced_path',edges=None)
def andersen(d):
 # Enumerate all models for small fixtures and intersect their facts.
 n,o=d['variables'],d['objects'];models=[]
 for bits in range(1<<(o*(n+o))):
  p=[{j for j in range(o) if bits>>(i*o+j)&1} for i in range(n+o)];v,m=p[:n],p[n:]
  if all((b in v[a] if k=='address' else v[b]<=v[a] if k=='copy' else all(m[j]<=v[a] for j in v[b]) if k=='load' else all(v[b]<=m[j] for j in v[a])) for k,a,b in d['constraints']):models.append(p)
 assert models
 p=[sorted(set.intersection(*(m[i] for m in models))) for i in range(n+o)]
 return dict(points_to=p[:n],memory=p[n:])
def allocation(d):
 best=None
 for x in itertools.product(*[[-1]+sorted(a) for a,w in d['variables']]):
  if any(x[a]>=0 and x[a]==x[b] for a,b in d['interference']):continue
  cost=sum(w for i,(a,w) in enumerate(d['variables']) if x[i]<0)+sum(w for a,b,w in d['copies'] if x[a]<0 or x[a]!=x[b])
  if best is None or (cost,x)<best:best=(cost,x)
 return dict(cost=best[0],assignment=list(best[1]))
def interval(d):
 # brute powerset represented via integer sets; hull after each merge
 g=d['graph'];lo,hi=d['domain'];ins=[set() for _ in range(g['nodes'])];outs=[set() for _ in ins];ins[g['entry']]=set(range(d['initial'][0],d['initial'][1]+1));guards={(a,b):set(range(p[0],p[1]+1)) for a,b,p in d['guards']}
 hull=lambda s:set(range(min(s),max(s)+1)) if s else set()
 while True:
  old=[set(s) for s in ins+outs]
  for u,s in enumerate(ins):
   if not s:continue
   a,b=d['transfers'][u];v={a*x+b for x in s}
   if not d['saturate'] and (min(v)<lo or max(v)>hi):return dict(status='unknown_domain_escape',escape_block=u,**{'in':None,'out':None})
   outs[u]=hull({max(lo,min(hi,x)) for x in v})
   for x,y in g['edges']:
    if x==u:ins[y]=hull(ins[y]|(outs[u]&guards[(x,y)] if (x,y) in guards else outs[u]))
  if ins+outs==old:break
 wire=lambda xs:[[min(s),max(s)] if s else None for s in xs]
 return dict(status='fixed_point',escape_block=None,**{'in':wire(ins),'out':wire(outs)})
REF=[frontier,loops,control,ssa,sccp,available,copies,matched,andersen,allocation,interval]
def eq(b,kind,args=(),table=(),preds=()):return dict(block=b,kind=kind,args=list(args),table=list(table),preds=list(preds))
def fixture():
 return [
 dict(graph=graph(),definitions=[[1,2],[0]]),
 dict(graph=graph(5,[[0,1],[1,2],[2,1],[2,3],[3,4]])),
 dict(graph=graph(),exit=3),
 dict(graph=graph(),variables=3,definitions=[[0,0,0],[1,1,2]],uses=[[0,1,1,None],[1,3,0,1],[1,3,0,2],[2,3,5,None],[1,1,2,None]]),
 dict(graph=graph(),domain=2,definitions=[eq(0,'table',table=[0]),eq(1,'table',table=[1]),eq(2,'table',table=[0]),eq(3,'phi',args=[1,2],preds=[1,2])],branches=[[0,[1,2]],None,None,None]),
 dict(graph=graph(),expressions=3,gen=[[0],[1],[1,2],[]],kill=[[],[0],[],[]]),
 dict(graph=graph(),variables=3,assignments=[[[0,1]],[[2,0]],[[2,1]],[[1,None]]]),
 dict(nodes=4,start=0,goal=3,max_stack=2,edges=[[0,1,1,3],[1,2,0,0],[2,3,2,3],[0,3,2,0]]),
 dict(variables=2,objects=2,constraints=[['address',0,0],['address',1,1],['store',0,1],['load',1,0]]),
 dict(registers=2,variables=[[[0,1],5],[[0,1],4],[[0],3]],interference=[[0,1],[1,2]],copies=[[0,2,2]]),
 dict(graph=graph(3,[[0,1],[1,1],[1,2]]),domain=[0,5],initial=[0,0],saturate=True,transfers=[[1,0],[1,1],[1,0]],guards=[[1,1,[0,3]],[1,2,[3,5]]])]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 # Every 3-node directed edge subset (nonself) with root 0. Independently
 # compare exact vertex deletion dominance and finite path fact intersections.
 pairs=[(a,b) for a in range(3) for b in range(3) if a!=b]
 for mask in range(64):
  g=graph(3,[list(p) for j,p in enumerate(pairs) if mask>>j&1]);r=reach(g,0)
  yield 0,dict(graph=g,definitions=[sorted(r),[0]])
  yield 1,dict(graph=g)
  if 2 in r and not any(a==2 for a,b in g['edges']) and r<=reach(g,2,reverse=True):yield 2,dict(graph=g,exit=2)
  yield 5,dict(graph=g,expressions=2,gen=[[0],[1],[]],kill=[[],[],[0]])
  yield 6,dict(graph=g,variables=3,assignments=[[[0,1]],[[2,0]],[[1,None]]])
 for cond in ('unknown','table'):
  for val in range(2):
   d=fixture()[4];d['definitions'][0]=eq(0,cond,table=[val] if cond=='table' else []);yield 4,d
 rng=random.Random(139)
 for _ in range(10):
  d=fixture()[3];d['uses']=[[rng.randrange(3),rng.choice([1,2]),rng.randrange(4),None] for j in range(5)];yield 3,d
  d=fixture()[7];d['max_stack']=rng.randrange(3);d['edges'][2][3]=rng.randrange(5);yield 7,d
  d=fixture()[8];d['constraints'].append([rng.choice(['copy','store','load']),rng.randrange(2),rng.randrange(2)]);yield 8,d
  d=fixture()[9];d['variables']=[[[0,1],rng.randrange(6)] for j in range(3)];d['copies'][0][2]=rng.randrange(5);yield 9,d
  d=fixture()[10];d['transfers'][1]=[rng.choice([-1,0,1]),rng.randrange(3)];d['saturate']=bool(rng.randrange(2));yield 10,d
def refusals():
 for i,d in enumerate(fixture()):d.clear();yield i,d
 d=fixture()[0];d['definitions']=[[4]];yield 0,d
 d=fixture()[2];d['exit']=1;yield 2,d
 d=fixture()[3];d['uses']=[[0,3,0,0]];yield 3,d
 d=fixture()[4];d['branches'][0]=[0,[1,1]];yield 4,d
 d=fixture()[5];d['gen']=[[0],[0],[]];yield 5,d
 d=fixture()[6];d['assignments'][0]=[[0,3]];yield 6,d
 d=fixture()[7];d['edges'][0][2]=4;yield 7,d
 d=fixture()[8];d['constraints'].append(['unknown',0,0]);yield 8,d
 d=fixture()[9];d['interference'].append([1,0]);yield 9,d
 d=fixture()[10];d['guards'].append([0,2,[0,2]]);yield 10,d
def examples():
 inputs={};ports={};steps=[];out={};source='loom 1;\nformula cfg_wave139;\n'
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+'_'+k;inputs[key]=d[k];ports[key]=t;source+=f'input {key}: {t};\n'
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+name+'_'+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in ps)+');\n'
 for name,*_ in OPS:source+=f'output {name} = $steps.{name};\n'
 return inputs,dict(schema=1,name='cfg_wave139',inputs=ports,steps=steps,outputs={name:dict(ref='steps.'+name) for name,*_ in OPS}),source,out
def exact(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==['--write-fixtures']:
  for k,v in (('input.json',inputs),('formula.json',formula),('expected.json',out)):(P/k).write_text(json.dumps(v,indent=2)+'\n')
  (P/'formula.loom').write_text(source);return
 exact(inputs,json.loads((P/'input.json').read_text()));exact(formula,json.loads((P/'formula.json').read_text()));exact(out,json.loads((P/'expected.json').read_text()));assert source==(P/'formula.loom').read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()]
 print(f'oracle-only {len(tests)} finite positives + bundle; native {len(tests)}/{len(list(refusals()))} planned')
 if sys.argv[1:]==['--oracle-only']:return
 if len(sys.argv)!=2:raise SystemExit('provide exact native binary')
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call('run-text',P/'formula.loom','--input',P/'input.json');b=call('run',P/'formula.json','--input',P/'input.json')
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/'input.json';j=p/'formula.json';l=p/'formula.loom'
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='cfg139_'+name,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
   l.write_text('loom 1; formula cfg139_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
   a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
