from itertools import permutations,combinations
def mask(xs):return sum(1<<i for i in xs)
def subsets(n):
 for k in range(n+1):yield from combinations(range(n),k)
def ref(x):
 n=x['band_node_count'];e=x['band_edges']
 b,p=min((max((abs(p.index(z['left'])-p.index(z['right'])) for z in e),default=0),p) for p in permutations(range(n)))
 sets=x['packing_sets'];w=x['packing_weights']
 cost,_,pack=min((-sum(w[i] for i in s),mask(s),s) for s in subsets(len(sets)) if sum(len(sets[i]) for i in s)==len(set().union(*(set(sets[i]) for i in s))))
 sc=x['robust_scenarios'];n=len(sc[0])
 wc,ass=min((max(sum(m[i][j] for i,j in enumerate(p)) for m in sc),p) for p in permutations(range(n)))
 d=x['disp_distances'];k=x['disp_count']
 val,_,dis=min((-sum(d[i][j] for i,j in combinations(s,2)),mask(s),s) for s in combinations(range(len(d)),k))
 e=x['degree_edges'];cap=x['degree_degrees']
 weight,_,ed=min((-sum(e[i]['weight'] for i in s),mask(s),s) for s in subsets(len(e)) if all(sum(v in (e[i]['left'],e[i]['right']) for i in s)<=c for v,c in enumerate(cap)))
 jobs=x['machines_jobs']
 def objective(a,b):
  return sum(jobs[j]['weight']*sum(jobs[z][f'duration_{m}'] for z in seq[:i+1]) for m,seq in (('a',a),('b',b)) for i,j in enumerate(seq))
 n=len(jobs)
 mc,order,split=min((objective(a,b),a+b,len(a)) for a0 in subsets(n) for a in permutations(a0) for b in permutations(set(range(n))-set(a0)))
 return {'band':{'bandwidth':b,'order':list(p)},'packing':{'weight':str(-cost),'indices':list(pack)},'robust':{'worst_cost':str(wc),'assignment':list(ass)},'disp':{'dispersion':str(-val),'indices':list(dis)},'degree':{'weight':str(-weight),'edge_indices':list(ed)},'machines':{'weighted_completion':str(mc),'machine_a':list(order[:split]),'machine_b':list(order[split:])}}
