"""Brute small alignment, matching, cuts, routing and clock-arc checks."""
from itertools import combinations

def reference(x):
    a,b=x["first"],x["second"]; options=[]
    def walk(i,j,value,last,first,second):
        if value<=0:return
        options.append((-value,(first,second,i,j)))
        if i<len(a) and j<len(b):
            walk(i+1,j+1,value+(x["match_score"] if a[i]==b[j] else -x["mismatch_penalty"]),"m",first,second)
        def charge(g):
            return x["gap_extend"] if last==g else x["gap_open"]
        if i<len(a):walk(i+1,j,value-charge("v"),"v",first,second)
        if j<len(b):walk(i,j+1,value-charge("h"),"h",first,second)
    for i,v in enumerate(a):
        for j,w in enumerate(b):
            if v==w:walk(i+1,j+1,x["match_score"],"m",i,j)
    alignment=dict(score=0,ranges=None)
    if options:
        neg,r=min(options)
        alignment=dict(score=-neg,ranges=dict(zip(("first_start","second_start","first_end","second_end"),r)))
    n=x["nodes"]
    weighted={(min(e["left"],e["right"]),max(e["left"],e["right"])):e["weight"] for e in x["weighted_edges"]}
    candidates=[]
    for k in range(len(weighted)+1):
        for edges in combinations(weighted,k):
            if len({p for a in edges for p in a})!=2*k:continue
            order=[0]*n
            for a,b in edges:order[a],order[b]=b+1,-1
            candidates.append((-sum(weighted[e] for e in edges),tuple(i for i in order if i>=0),sorted(edges)))
    negative,_,m=min(candidates)
    matching=dict(weight_decimal=str(-negative),pairs=[dict(left=a,right=b) for a,b in m])
    cuts=[]
    for k in range(1,n):
        for side in combinations(range(n),k):
            if 0 not in side:continue
            cost=sum(e["weight"] for e in x["cut_edges"] if (e["left"] in side)!=(e["right"] in side))
            cuts.append((cost,sum(2**j for j in side),side))
    value,_,side=min(cuts)
    cut=dict(weight_decimal=str(value),left=list(side),right=[i for i in range(n) if i not in side])

    current={frozenset((e["left"],e["right"])) for e in x["fill_edges"]}
    remaining=set(range(n));order=[];fill=[]
    while remaining:
        degrees={v:sum(v in e for e in current) for v in remaining}
        v=min(remaining,key=lambda v:(degrees[v],v));order.append(v)
        neighborhood=sorted(w for w in remaining-{v} if frozenset((v,w)) in current)
        for a,b in combinations(neighborhood,2):
            e=frozenset((a,b))
            if e not in current:
                fill.append(dict(removed=v,left=a,right=b));current.add(e)
        current={e for e in current if v not in e}
        remaining.remove(v)

    grid=x["grid"];s,t=tuple(x["start"]),tuple(x["goal"])
    free={(i,j) for i,r in enumerate(grid) for j,b in enumerate(r) if b}
    moves=[(-1,0),(0,-1),(0,1),(1,0)];routes=[]
    def route(p,sequence):
        a,b=p[-1]
        if p[-1]==t:
            routes.append((sum(i!=j for i,j in zip(sequence,sequence[1:])),len(sequence),sequence,p));return
        for i,(u,v) in enumerate(moves):
            c=(a+u,b+v)
            if c in free and c not in p:route(p+[c],sequence+(i,))
    route([s],())
    if routes:
        turns,steps,_,p=min(routes)
        gridout=dict(reachable=True,turns=turns,steps=steps,path=[dict(row=i,column=j) for i,j in p])
    else:gridout=dict(reachable=False,turns=None,steps=None,path=None)

    period=x["period"]
    arcs=[{i for i in range(period) if (i-a["start"])%period<=(a["end"]-a["start"])%period}
          for a in x["arcs"]]
    opt=next(k for k in range(period+1) if any(all(set(p)&a for a in arcs)
                                              for p in combinations(range(period),k)))
    constructed=[]
    for a in x["arcs"]:
        p=a["end"]
        unavailable=[{(i-p)%period for i in v} for v in arcs if p not in v]
        points=[p]
        while unavailable:
            q=min(map(max,unavailable))
            points.append((p+q)%period)
            unavailable=[v for v in unavailable if q not in v]
        constructed.append(sorted(points))
    p=min(constructed,key=lambda z:(len(z),z)) if constructed else []
    assert len(p)==opt and all(set(p)&a for a in arcs)
    return dict(alignment=alignment,matching=matching,cut=cut,fill=dict(order=order,fill_edges=fill),
                route=gridout,stabbing=dict(count=opt,points=p))
