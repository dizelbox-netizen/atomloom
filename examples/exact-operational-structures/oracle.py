"""Independent enumeration of toy orders, policies and coalition worlds."""
from itertools import permutations, product

def reference(x):
    vertices=range(x["node_count"])
    edges=[(a["from"],a["to"]) for a in x["arcs"]]
    orders=[p for p in permutations(vertices) if all(p.index(a)<p.index(b) for a,b in edges)]
    dag=dict(orders=len(orders),lex_first=list(min(orders)))
    def replay(p):
        live=set();peak=0;todo=set(p)
        for i in p:
            live.add(i);peak=max(peak,sum(x["sizes"][j] for j in live))
            todo.remove(i)
            live &= {a for a,b in edges if b in todo}
        return peak
    peak,p=min((replay(p),p) for p in orders)
    live=dict(minimum_peak_decimal=str(peak),order=list(p))

    penalties,req,capacity=x["penalties"],x["requests"],x["capacity"]
    def histories(i,resident):
        if i==len(req):
            yield 0,(),[]
            return
        k=req[i];hit=k in resident
        victims=sorted(resident) if not hit and capacity and len(resident)==capacity else [None]
        for j in victims:
            post=(resident|{k})-{j} if capacity else set()
            for cost,ties,events in histories(i+1,post):
                yield cost+(0 if hit else penalties[k]),(-1 if j is None else j,)+ties,[
                    dict(ordinal=i,hit=hit,evicted=j)]+events
    cost,_,events=min(histories(0,set()),key=lambda t:t[:2])
    cache=dict(penalty_decimal=str(cost),events=events)

    grid=x["grid"]
    rectangles=[]
    for u in range(len(grid)):
        for l in range(len(grid[u])):
            for d in range(u+1,len(grid)+1):
                for r in range(l+1,len(grid[u])+1):
                    rectangles.append((-sum(sum(row[l:r]) for row in grid[u:d]),(u,l,d,r)))
    rect=dict(sum_decimal=None,rectangle=None)
    if rectangles:
        s,c=min(rectangles)
        rect=dict(sum_decimal=str(-s),rectangle=dict(zip(("top","left","bottom","right"),c)))

    p,q=x["numerator"],x["denominator"];a=x["values"]
    def nearest(v):
        return sorted(v)[-(-p*len(v)//q)-1]
    sensitivity=dict(estimate=nearest(a),after_removal=[dict(removed_ordinal=i,estimate=nearest(a[:i]+a[i+1:]))
                                                       for i in range(len(a))])
    w,t=x["weights"],x["threshold"];pivotal=[]
    for i,v in enumerate(w):
        rest=w[:i]+w[i+1:]
        counts=[sum(a*b for a,b in zip(rest,choice)) for choice in product((0,1),repeat=len(rest))]
        pivotal.append(dict(ordinal=i,pivotal_coalitions=sum(c<t<=c+v for c in counts),
                           other_coalitions=len(counts)))
    return dict(dag=dag,cache=cache,rectangle=rect,sensitivity=sensitivity,live=live,pivotal=pivotal)
