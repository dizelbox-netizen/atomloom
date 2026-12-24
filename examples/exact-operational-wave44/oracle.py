"""Independent small exhaustive operational-model reference."""
from itertools import permutations,product,combinations
def ref(x):
 n=x['feedback_node_count'];arcs=x['feedback_arcs']
 a=min((sum(e['weight'] for e in arcs if p.index(e['from'])>p.index(e['to'])),p) for p in permutations(range(n)))
 result={'feedback':{'cost':str(a[0]),'order':list(a[1])}}
 intervals=x['intervals_intervals'];cap=x['intervals_capacity'];best=None
 for count in range(len(intervals)+1):
  for p in combinations(range(len(intervals)),count):
   changes=[]
   for i in p:
    e=intervals[i];changes.extend([(e['start'],1),(e['end'],-1)])
   occupancy=0;good=True
   for _,event in sorted(changes):
    occupancy+=event
    if occupancy>cap:good=False;break
   if good:
    candidate=(-sum(intervals[i]['weight'] for i in p),p)
    if best is None or candidate<best:best=candidate
 result['intervals']={'weight':str(-best[0]),'indices':list(best[1])}
 # Exhaustively search all words of increasing length; no overlap construction.
 words=[tuple(s) for s in x['super_strings']]; alphabet=sorted(set(v for s in words for v in s))
 def includes(q,w):return not w or any(q[i:i+len(w)]==w for i in range(len(q)-len(w)+1))
 answer=None
 for count in range(sum(map(len,words))+1):
  for q in product(alphabet,repeat=count):
   if all(includes(q,w) for w in words):answer=q;break
  if answer is not None:break
 assert answer is not None
 result['super']={'length':len(answer),'tokens':list(answer)}
 jobs=x['setup_jobs'];setup=x['setup_setup'];initial=x['setup_initial_setup']
 def objective(q):return sum((jobs[j]['duration']+(initial[j] if i==0 else setup[q[i-1]][j]))*sum(jobs[k]['weight'] for k in q[i:]) for i,j in enumerate(q))
 best=min((objective(q),q) for q in permutations(range(len(jobs))))
 result['setup']={'weighted_completion':str(best[0]),'order':list(best[1])}
 unary=x['labels_unary'];edges=x['labels_edges'];best=None
 for q in product(*[range(len(row)) for row in unary]):
  if any(unary[i][j] is None for i,j in enumerate(q)):continue
  z=sum(unary[i][j] for i,j in enumerate(q))+sum(e['weight'] for e in edges if q[e['left']]!=q[e['right']])
  if best is None or (z,q)<best:best=z,q
 result['labels']={'feasible':best is not None,'cost':str(best[0]) if best is not None else None,'labels':list(best[1]) if best is not None else None}
 c=x['path_costs'];s=x['path_start'];t=x['path_end'];best=None
 if len(c)==1:best=0,(s,)
 else:
  for middle in permutations(i for i in range(len(c)) if i not in (s,t)):
   q=(s,*middle,t);weights=[c[u][v] for u,v in zip(q,q[1:])]
   if any(w is None for w in weights):continue
   z=sum(weights)
   if best is None or (z,q)<best:best=z,q
 result['path']={'feasible':best is not None,'cost':str(best[0]) if best is not None else None,'order':list(best[1]) if best is not None else None}
 return result
