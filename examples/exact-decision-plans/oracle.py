"""Independent enumeration for tiny synthetic inputs."""
from itertools import combinations, permutations, product

def reference(x):
    d=x["dimensions"]
    def all_products(i,j):
        if j-i==1:
            yield 0,(),[]
            return
        for k in range(i+1,j):
            for a,sa,p in all_products(i,k):
                for b,sb,q in all_products(k,j):
                    yield a+b+d[i]*d[k]*d[j],(k,)+sa+sb,p+q+[dict(first=i,split=k,end=j)]
    c,_,p=min(all_products(0,len(d)-1),key=lambda t:t[:2])
    chain=dict(scalar_work_decimal=str(c),products=p)
    source,target,n=x["source"],x["target"],x["node_count"]
    if source==target:
        route=dict(reachable=True,bottleneck=None,nodes=[source])
    else:
        capacities={(a["from"],a["to"]):a["capacity"] for a in x["capacity_arcs"]}
        possible=[]
        others=[i for i in range(n) if i not in (source,target)]
        for k in range(len(others)+1):
            for t in permutations(others,k):
                path=(source,)+t+(target,)
                vals=[capacities.get((a,b),0) for a,b in zip(path,path[1:])]
                if min(vals)>0:possible.append((-min(vals),len(path),path))
        if not possible:route=dict(reachable=False,bottleneck=None,nodes=None)
        else:
            neg,_,path=min(possible)
            route=dict(reachable=True,bottleneck=-neg,nodes=list(path))
    arcs=x["cost_arcs"]
    plans=[]
    for p in combinations(range(len(arcs)),n-1):
        reached={source}
        while True:
            more={arcs[i]["to"] for i in p if arcs[i]["from"] in reached}
            if more<=reached:break
            reached |= more
        if len(reached)==n:
            s=tuple(sorted(p,key=lambda i:arcs[i]["to"]))
            plans.append((sum(arcs[i]["cost"] for i in s),s))
    if plans:
        cost,s=min(plans);tree=dict(feasible=True,cost_decimal=str(cost),arc_ordinals=list(s))
    else:tree=dict(feasible=False,cost_decimal=None,arc_ordinals=None)
    precedence=[]
    for i,j in combinations(range(len(x["windows"])),2):
        a,b=x["windows"][i],x["windows"][j]
        # Endpoints suffice for strict orders; equality requires interval intersection.
        relations={(p>q)-(p<q) for p,q in product(a.values(),b.values())}
        equal=any(p["earliest"]<=q["earliest"]<=p["latest"] for p,q in ((a,b),(b,a)))
        precedence.append(dict(left=i,right=j,left_before_possible=-1 in relations,
                               right_before_possible=1 in relations,same_tick_possible=equal))
    def disagr(order):
        return sum(row.index(a)>row.index(b) for a,b in combinations(order,2) for row in x["ballots"])
    disagreements,k=min((disagr(o),o) for o in permutations(range(x["candidate_count"])))
    ranking=dict(disagreements=disagreements,order=list(k))
    costs=x["costs"]
    choices=[]
    for s in permutations(range(len(costs))):
        c=[costs[a][b] for a,b in zip(s,s[1:])]
        if None not in c:choices.append((sum(c),s))
    if choices:
        cost,s=min(choices);sequence=dict(feasible=True,cost_decimal=str(cost),order=list(s))
    else:sequence=dict(feasible=False,cost_decimal=None,order=None)
    return dict(chain=chain,route=route,tree=tree,precedence=precedence,ranking=ranking,sequence=sequence)
