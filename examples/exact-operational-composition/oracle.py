"""Independent graph/subset, path distance and balanced substring checks."""
from itertools import combinations,product

def reference(x):
    w=x["weights"];terminal=set(x["terminals"]);nodes=range(len(w))
    edges={(a["left"],a["right"]) for a in x["edges"]}
    candidates=[]
    for k in range(len(w)+1):
        for q in combinations(nodes,k):
            if not terminal<=set(q):continue
            reach={next(iter(terminal))}
            while True:
                seen=reach|{v for a,b in edges for u,v in ((a,b),(b,a)) if u in reach and v in q}
                if seen==reach:break
                reach=seen
            if reach==set(q):candidates.append((sum(w[i] for i in q),sum(2**i for i in q),q))
    connector=dict(feasible=False,weight_decimal=None,selected=None)
    if candidates:
        cost,_,q=min(candidates);connector=dict(feasible=True,weight_decimal=str(cost),selected=list(q))
    loads=x["loads"]
    def balances(p):return [sum(v if b==0 else -v for v,b in zip(loads[:i+1],p[:i+1])) for i in range(len(loads))]
    cost,q=min((max(map(abs,balances(p)),default=0),p) for p in product((0,1),repeat=len(loads)))
    partition=dict(peak_decimal=str(cost),rows=[dict(ordinal=i,group=b,balance_decimal=str(t)) for i,(b,t) in enumerate(zip(q,balances(q)))])
    nodes=x["nodes"];precedence=[]
    for i,r in enumerate(x["arcs"]):
        gap=nodes[r["to"]]["start"]-nodes[r["from"]]["end"]
        precedence.append(dict(arc_ordinal=i,gap_decimal=str(gap),violated=gap<0))
    def distance(a,b):
        if not a or not b:return None
        distances=[min((abs(v-w),j) for j,w in enumerate(b)) for v in a]
        i=max(range(len(a)),key=lambda i:(distances[i][0],-i))
        d,j=distances[i]
        return dict(distance_decimal=str(d),from_ordinal=i,nearest_ordinal=j)
    hausdorff=dict(first_to_second=distance(x["first"],x["second"]),second_to_first=distance(x["second"],x["first"]))
    w={tuple(sorted((e["left"],e["right"]))):e["weight"] for e in x["pair_edges"]}
    def crossing(e,f):
        a,b=e;c,d=f
        return a<c<b<d or c<a<d<b
    matchings=[]
    for k in range(len(w)+1):
        for p in combinations(w,k):
            if len({i for e in p for i in e})!=2*k or any(crossing(a,b) for a,b in combinations(p,2)):continue
            d=[0]*x["node_count"]
            for i,j in p:d[i]=j+1;d[j]=-1
            matchings.append((-sum(w[e] for e in p),tuple(v for v in d if v>=0),sorted(p)))
    cost,_,p=min(matchings);matching=dict(weight_decimal=str(-cost),pairs=[dict(left=a,right=b) for a,b in p])
    events=x["events"]
    def balanced(p):
        stack=[]
        for e in p:
            if e["kind"]=="open":stack.append(e["tag"])
            elif not stack or stack.pop()!=e["tag"]:return False
        return not stack
    best=min([(0,0)]+[(-(j-i),i) for i in range(len(events)) for j in range(i+1,len(events)+1) if balanced(events[i:j])])
    length=-best[0];nested=dict(length=length,span=dict(start=best[1],end=best[1]+length) if length else None)
    return dict(connector=connector,partition=partition,precedence=precedence,hausdorff=hausdorff,
                matching=matching,nested=nested)
