"""Brute tiny independent witnesses; no dependencies or formula dispatch."""
from itertools import permutations, product
from collections import deque


def reference(x):
    jobs=x["weighted"]
    def tardiness(order):
        elapsed=cost=0
        for i in order:
            j=jobs[i]
            elapsed+=j["duration"]
            cost+=max(elapsed-j["due"],0)*j["weight"]
        return cost
    order=min(permutations(range(len(jobs))),key=lambda p:(tardiness(p),p))
    jobs_edf=x["released"]
    # Assign individual clock ticks exhaustively for tiny integer-window fixtures.
    ticks=range(min((j["release"] for j in jobs_edf),default=0),
                max((j["deadline"] for j in jobs_edf),default=0))
    choices=[[-1]+[i for i,j in enumerate(jobs_edf) if j["release"]<=t<j["deadline"]] for t in ticks]
    feasible=any(all(p.count(i)==j["duration"] for i,j in enumerate(jobs_edf)) for p in product(*choices))
    segments=[]
    if feasible:
        # Independently simulate each tick with ordinal EDF, then coalesce.
        remainder=[j["duration"] for j in jobs_edf]
        for t,allowed in zip(ticks,choices):
            available=[i for i in allowed if i>=0 and remainder[i]]
            if not available:continue
            i=min(available,key=lambda i:(jobs_edf[i]["deadline"],i))
            remainder[i]-=1
            if segments and segments[-1]["job"]==i and segments[-1]["end"]==t:
                segments[-1]["end"]=t+1
            else:segments.append(dict(job=i,start=t,end=t+1))
        assert not any(remainder)
    arr=x["order"][:]
    swaps=[]
    for i in range(len(arr)):
        j=arr.index(i)
        if j!=i:
            arr[i],arr[j]=arr[j],arr[i]
            swaps.append(dict(left=i,right=j))
    start=tuple(x["order"]);target=tuple(sorted(start));queue=deque([(start,0)]);seen={start}
    while queue:
        p,d=queue.popleft()
        if p==target:
            assert len(swaps)==d
            break
        for i in range(len(p)):
            for j in range(i+1,len(p)):
                q=list(p);q[i],q[j]=q[j],q[i];q=tuple(q)
                if q not in seen:seen.add(q);queue.append((q,d+1))
    refs=x["references"];reuse=[]
    for i,v in enumerate(refs):
        earlier=[j for j in range(i) if refs[j]==v]
        reuse.append(dict(ordinal=i,distance=len(set(refs[earlier[-1]+1:i])) if earlier else None))
    shares=max((p for p in product(*(range(d+1) for d in x["demands"])) if sum(p)<=x["budget"]),
               key=lambda p:(tuple(sorted(p)),p))
    weights=x["weights"]
    def merge(a,b):
        if b-a<2:return (0,[])
        # All legal root splits define all order-respecting full trees.
        opts=[]
        for c in range(a+1,b):
            u,p=merge(a,c);v,q=merge(c,b)
            opts.append((u+v+sum(weights[a:b]),c,p+q+[dict(start=a,split=c,end=b)]))
        total,_,path=min(opts,key=lambda e:e[:2])
        return total,path
    cost,merges=merge(0,len(weights))
    return dict(tardiness=dict(cost_decimal=str(tardiness(order)),order=list(order)),
        edf=dict(feasible=feasible,segments=segments if feasible else None),
        swaps=swaps,reuse=reuse,shares=[dict(ordinal=i,allocated=n) for i,n in enumerate(shares)],
        merges=dict(cost_decimal=str(cost),merges=merges))
