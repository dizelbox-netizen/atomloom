from itertools import permutations,product,combinations
from fractions import Fraction
from math import prod
def best(xs):return min(xs,default=None)
def ref(x):
 m=x['roster_costs'];cap=x['roster_max_shifts'];n=len(m)
 r=best((sum(m[i][j] for i,j in enumerate(p)),p) for p in product(range(len(cap)),repeat=n) if all(m[i][j] is not None for i,j in enumerate(p)) and all(a!=b for a,b in zip(p,p[1:])) and all(p.count(i)<=v for i,v in enumerate(cap)))
 jobs=x['shop_jobs'];mc=x['shop_machine_count'];labels=tuple(j for j,row in enumerate(jobs) for _ in row)
 def shop(p):
  done=[0]*len(jobs);free=[0]*mc;idx=[0]*len(jobs)
  for j in p:
   t=jobs[j][idx[j]];idx[j]+=1;m=t['machine'];done[j]=free[m]=max(done[j],free[m])+t['duration']
  return max(done,default=0),p
 sh=min(map(shop,set(permutations(labels))))
 m=x['routes_costs'];d=x['routes_demands'];cap=x['routes_capacity'];v=x['routes_vehicle_count'];n=len(d)
 def routes(p,mask):
  split=[0]+[i+1 for i in range(len(p)-1) if mask>>i&1]+[len(p)]
  rs=[p[a:b] for a,b in zip(split,split[1:]) if b>a]
  if len(rs)>v or any(sum(d[j] for j in s)>cap for s in rs):return None
  ds=[(0,)+tuple(j+1 for j in s)+(0,) for s in rs]
  return sum(m[a][b] for s in ds for a,b in zip(s,s[1:])),p,mask,[list(s) for s in rs]
 rt=best(q for p in permutations(range(n)) for z in range(1<<max(0,n-1)) if (q:=routes(p,z)) is not None)
 ts=x['project_tasks'];cap=x['project_capacity'];h=x['project_horizon'];n=len(ts)
 def valid(p):return all(p[j]+ts[j]['duration']<=p[i] for i,t in enumerate(ts) for j in t['predecessors']) and all(sum(t['demand'] for s,t in zip(p,ts) if s<=u<s+t['duration'])<=cap for u in range(h))
 pr=best((max((s+t['duration'] for s,t in zip(p,ts)),default=0),p) for p in product(*(range(max(0,h-t['duration']+1)) for t in ts)) if valid(p))
 m=x['facility_costs'];d=x['facility_demands'];cap=x['facility_capacities'];o=x['facility_opening_costs'];n=len(d)
 fa=best((sum(m[i][j] for i,j in enumerate(p))+sum(o[j] for j in set(p)),p) for p in product(range(len(cap)),repeat=n) if all(m[i][j] is not None for i,j in enumerate(p)) and all(sum(d[i] for i,j in enumerate(p) if j==k)<=v for k,v in enumerate(cap)))
 ps=x['selection_projects'];budget=x['selection_budget'];minimum=Fraction(x['selection_minimum_reliability_per_million'],1000000)
 def feasible(p):return all(set(ps[i]['prerequisites'])<=set(p) for i in p) and sum(ps[i]['cost'] for i in p)<=budget and prod(Fraction(ps[i]['reliability_per_million'],1000000) for i in p)>=minimum
 reward,_,sel=min((-sum(ps[i]['reward'] for i in p),sum(1<<i for i in p),p) for k in range(len(ps)+1) for p in combinations(range(len(ps)),k) if feasible(p))
 return {'roster':{'feasible':r is not None,'cost':str(r[0]) if r else None,'workers':list(r[1]) if r else []},'shop':{'makespan':str(sh[0]),'job_dispatch':list(sh[1])},'routes':{'feasible':rt is not None,'cost':str(rt[0]) if rt else None,'routes':rt[3] if rt else []},'project':{'feasible':pr is not None,'makespan':pr[0] if pr else None,'starts':list(pr[1]) if pr else []},'facility':{'feasible':fa is not None,'cost':str(fa[0]) if fa else None,'facilities':list(fa[1]) if fa else []},'selection':{'reward':str(-reward),'indices':list(sel)}}
