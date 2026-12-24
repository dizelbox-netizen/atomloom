"""Independent finite toy search and exact ledger models."""
from itertools import permutations,product,combinations
from heapq import heappop,heappush
from collections import Counter,defaultdict

def reference(x):
    grid=x["grid"];free={(i,j) for i,r in enumerate(grid) for j,b in enumerate(r) if b}
    start=(tuple(x["start_a"]),tuple(x["start_b"]));goal=(tuple(x["goal_a"]),tuple(x["goal_b"]))
    moves=[(0,0),(-1,0),(0,-1),(0,1),(1,0)]
    q=[(0,(),(start,))];visited=set()
    rout=dict(reachable=False,steps=None,positions=None)
    while q:
        steps,seq,p=heappop(q);a,b=p[-1]
        if (a,b) in visited:continue
        visited.add((a,b))
        if (a,b)==goal:
            rout=dict(reachable=True,steps=steps,positions=[dict(a=list(v),b=list(w)) for v,w in p]);break
        for i,j in product(range(5),repeat=2):
            c=tuple(v+w for v,w in zip(a,moves[i]));d=tuple(v+w for v,w in zip(b,moves[j]))
            if c in free and d in free and c!=d and (c,d)!=(b,a) and (c,d) not in visited:
                heappush(q,(steps+1,seq+((i,j),),p+((c,d),)))
    jobs=x["jobs"];pred=[(a["from"],a["to"]) for a in x["arcs"]]
    def weighted(p):
        time=cost=0
        for i in p:time+=jobs[i]["duration"];cost+=time*jobs[i]["weight"]
        return cost
    c,p=min((weighted(p),p) for p in permutations(range(len(jobs))) if all(p.index(a)<p.index(b) for a,b in pred))
    completion=dict(cost_decimal=str(c),order=list(p))
    obs=x["observations"];tx=list(dict.fromkeys(r["transaction"] for r in obs));c=Counter()
    for a,b in combinations(obs,2):
        if a["transaction"]!=b["transaction"] and a["key"]==b["key"] and "write" in (a["kind"],b["kind"]):
            c[a["transaction"],b["transaction"]]+=1
    arcs=[dict(**{"from":a,"to":b},conflicts=c[a,b]) for a,b in product(tx,repeat=2) if c[a,b]]
    valid=[p for p in permutations(tx) if all(p.index(a)<p.index(b) for a,b in c)]
    best=min(valid,key=lambda p:tuple(tx.index(v) for v in p),default=None)
    serial=dict(serializable=best is not None,arcs=arcs,order=None if best is None else list(best))
    claims=x["claims"];work=x["available"][:];done=[]
    def available(job,w):
        return all(m-a<=v for m,a,v in zip(job["maximum"],job["allocated"],w))
    def can_finish(p):
        w=x["available"][:]
        for i in p:
            if not available(claims[i],w):return False
            w=[a+b for a,b in zip(w,claims[i]["allocated"])]
        return True
    safe=any(can_finish(p) for p in permutations(range(len(claims))))
    while True:
        pick=next((i for i,r in enumerate(claims) if i not in done and available(r,work)),None)
        if pick is None:break
        done.append(pick);work=[a+b for a,b in zip(work,claims[pick]["allocated"])]
    assert safe==(len(done)==len(claims))
    banker=dict(safe=safe,completion_order=done,work_decimal=list(map(str,work)),
        blocked=[dict(ordinal=i,deficits_decimal=[str(max(0,m-a-w)) for m,a,w in zip(j["maximum"],j["allocated"],work)])
                 for i,j in enumerate(claims) if i not in done])
    nodes=x["nodes"];costs=x["costs"]
    def orders(i):
        r=nodes[i]
        if r["leaf"]>=0:
            yield (r["leaf"],);return
        a,b=[j for j,v in enumerate(nodes) if v["parent"]==i]
        for u,v in product(orders(a),orders(b)):
            yield u+v;yield v+u
    plans=[]
    for p in orders(0) if nodes else [()]:
        c=[costs[a][b] for a,b in zip(p,p[1:])]
        if None not in c:plans.append((sum(c),p))
    leaf=dict(feasible=False,cost_decimal=None,order=None)
    if plans:
        c,p=min(plans);leaf=dict(feasible=True,cost_decimal=str(c),order=list(p))
    edges=x["edges"];n=x["node_count"];adj=defaultdict(list)
    for i,e in enumerate(edges):
        a,b=e["left"],e["right"];adj[a].append((b,i,e["weight"]));adj[b].append((a,i,e["weight"]))
    vertices=sorted(adj)
    def paths(a,b,seen):
        if a==b:yield 0,();return
        for v,i,w in adj[a]:
            if v not in seen:
                for c,p in paths(v,b,seen|{v}):yield c+w,(i,)+p
    coverage=dict(feasible=False,cost_decimal=None,extra_decimal=None,augmentations=None)
    connected=not vertices or all(any(paths(vertices[0],j,{vertices[0]})) for j in vertices[1:])
    if connected:
        odd=[i for i in vertices if len(adj[i])%2]
        def pairings(odds):
            if not odds:yield 0,(),[];return
            a,*rest=odds
            for b in rest:
                cost,p=min(paths(a,b,{a}),key=lambda x:(x[0],len(x[1]),x[1]))
                for c,seq,rows in pairings([j for j in rest if j!=b]):
                    yield cost+c,(b,)+seq,[dict(left=a,right=b,distance_decimal=str(cost),edge_ordinals=list(p))]+rows
        extra,_,rows=min(pairings(odd),key=lambda p:p[:2])
        coverage=dict(feasible=True,cost_decimal=str(sum(e["weight"] for e in edges)+extra),extra_decimal=str(extra),augmentations=rows)
    return dict(grid=rout,completion=completion,serial=serial,banker=banker,leaf=leaf,coverage=coverage)
