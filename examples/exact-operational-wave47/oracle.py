"""Brute-force reference independent of the native algorithms; tiny fixtures only."""
from fractions import Fraction
from itertools import permutations, product, combinations

def facility(flows,distances):
    n=len(flows)
    score,p=min((sum(flows[i][j]*distances[p[i]][p[j]] for i in range(n) for j in range(n)),p)
                for p in permutations(range(n)))
    return dict(cost=str(score),locations=list(p))

def battery(demand,prices,capacity,initial,terminal,max_change):
    n=len(demand);options=[]
    if not n:
        return dict(feasible=initial==terminal,cost="0" if initial==terminal else None,
                    states=[initial] if initial==terminal else [],purchased=[])
    for internal in product(range(capacity+1),repeat=n-1):
        states=(initial,*internal,terminal)
        delta=[b-a for a,b in zip(states,states[1:])]
        bought=[q+d for q,d in zip(demand,delta)]
        if all(abs(d)<=max_change for d in delta) and all(q>=0 for q in bought):
            options.append((sum(q*p for q,p in zip(bought,prices)),states,bought))
    if not options:return dict(feasible=False,cost=None,states=[],purchased=[])
    cost,states,bought=min(options)
    return dict(feasible=True,cost=str(cost),states=list(states),purchased=list(map(str,bought)))

def partitions(indices):
    if not indices:
        yield []
        return
    first,*tail=indices
    for r in range(len(tail)+1):
        for other in combinations(tail,r):
            group=(first,*other)
            rest=[i for i in tail if i not in other]
            for p in partitions(rest):yield [group,*p]

def batches(weights,capacity,incompatibilities):
    forbidden={frozenset((e["left"],e["right"])) for e in incompatibilities}
    options=[]
    for p in partitions(list(range(len(weights)))):
        if all(sum(weights[i] for i in group)<=capacity and not any(frozenset(pair) in forbidden for pair in combinations(group,2)) for group in p):
            a=[0]*len(weights)
            for k,g in enumerate(p):
                for i in g:a[i]=k
            options.append((len(p),a))
    if not options:return dict(feasible=False,batch_count=None,assignment=[])
    k,a=min(options)
    return dict(feasible=True,batch_count=k,assignment=a)

def cycles(node_count,edges):
    costs={(e["from"],e["to"]):e["cost"] for e in edges}
    choices=[]
    for length in range(1,node_count+1):
        for p in permutations(range(node_count),length):
            if p[0]!=min(p):continue
            links=list(zip(p,p[1:]+p[:1]))
            if all(e in costs for e in links):
                total=sum(costs[e] for e in links)
                choices.append((Fraction(total,length),p,total))
    if not choices:return dict(feasible=False,mean=None,total=None,cycle=[])
    mean,p,total=min(choices)
    return dict(feasible=True,mean=dict(numerator=str(mean.numerator),denominator=str(mean.denominator)),total=str(total),cycle=list(p))

operations=[
    ("layout","optimization.minimum_quadratic_facility_assignment_int",facility,{"flows":"array","distances":"array"}),
    ("storage","optimization.minimum_cost_battery_dispatch_int",battery,{"demand":"array","prices":"array","capacity":"int64","initial":"int64","terminal":"int64","max_change":"int64"}),
    ("batches","optimization.minimum_capacity_incompatible_batches_int",batches,{"weights":"array","capacity":"int64","incompatibilities":"records"}),
    ("cycles","optimization.minimum_mean_directed_cycle_int",cycles,{"node_count":"int64","edges":"records"}),
]

def oracle(d):
    return {name:fn(**{key:d[f"{name}_{key}"] for key in ports}) for name,_,fn,ports in operations}
