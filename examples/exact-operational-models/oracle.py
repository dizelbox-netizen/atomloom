"""Independent small exhaustive exact model oracle."""
from itertools import combinations,permutations,product

def reference(x):
    tokens=x["tokens"];dictionary=x["dictionary"]
    def parses(i):
        if i==len(tokens):
            yield 0,(),[]
            return
        for j,d in enumerate(dictionary):
            k=i+len(d["tokens"])
            if tokens[i:k]==d["tokens"]:
                for cost,path,rows in parses(k):
                    yield cost+d["cost"],(j,)+path,[dict(dictionary_ordinal=j,start=i,end=k)]+rows
    v=min(parses(0),default=None)
    segmentation=dict(feasible=False,cost_decimal=None,segments=None) if v is None else dict(feasible=True,cost_decimal=str(v[0]),segments=v[2])
    n=x["node_count"]
    # Enumerate assignments and canonicalize group IDs by first appearance.
    canonical=set()
    for a in product(range(n),repeat=n):
        labels={};canonical.add(tuple(labels.setdefault(v,len(labels)) for v in a))
    def disagreement(a):
        return sum(v["together_cost"] if a[v["left"]]==a[v["right"]] else v["apart_cost"] for v in x["evidence"])
    cost,a=min((disagreement(a),a) for a in canonical)
    partition=dict(cost_decimal=str(cost),assignment=[dict(ordinal=i,group=v) for i,v in enumerate(a)])
    p=x["points"];candidates=[]
    for k in range(1,len(p)+1):
        for c in permutations(range(len(p)),k):
            if all(p[i]["x"]<p[j]["x"] and p[i]["y"]<p[j]["y"] for i,j in zip(c,c[1:])):
                candidates.append((-sum(p[i]["weight"] for i in c),c))
    chain=dict(weight_decimal=None,ordinals=None)
    if candidates:
        weight,pick=min(candidates);chain=dict(weight_decimal=str(-weight),ordinals=list(pick))
    choices=[]
    for a in combinations(range(n),x["left_count"]):
        cost=sum(e["weight"] for e in x["edges"] if (e["left"] in a)!=(e["right"] in a))
        choices.append((cost,sum(1<<i for i in a),a))
    cost,_,a=min(choices);cut=dict(weight_decimal=str(cost),left=list(a),right=[i for i in range(n) if i not in a])
    sa,sb=x["signal_a"],x["signal_b"];pieces=[]
    for i,a in enumerate(sa):
        for j,b in enumerate(sb):
            lo=max(a["start"],b["start"]);hi=min(a["end"],b["end"])
            if lo<hi:pieces.append(dict(first_ordinal=i,second_ordinal=j,start=lo,end=hi,
                                       product_integral_decimal=str((hi-lo)*a["value"]*b["value"])))
    overlap=sum(r["end"]-r["start"] for r in pieces)
    measure=lambda s:sum(r["end"]-r["start"] for r in s)
    integral=dict(integral_decimal=str(sum(int(r["product_integral_decimal"]) for r in pieces)),
          overlap_ticks_decimal=str(overlap),first_only_ticks_decimal=str(measure(sa)-overlap),
          second_only_ticks_decimal=str(measure(sb)-overlap),intersections=pieces)
    k=x["length"]
    common=set(combinations(x["first"],k))&set(combinations(x["second"],k))
    shared=dict(distinct_count=len(common),lex_first=list(min(common)) if common else None)
    return dict(segmentation=segmentation,partition=partition,chain=chain,cut=cut,integral=integral,common=shared)
