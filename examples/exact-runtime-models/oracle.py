"""Independent tiny enumeration, tuple identity and Fraction reference."""
from itertools import permutations,product
from fractions import Fraction
from collections import Counter,defaultdict
from functools import lru_cache

def reference(x):
    a,b=x["source"],x["target"];paths=[]
    edges={(r["from"],r["to"]):r for r in x["path_arcs"]}
    if a==b:paths=[(0,0,1,(a,))]
    else:
        other=[i for i in range(x["node_count"]) if i not in (a,b)]
        for k in range(len(other)+1):
            for t in permutations(other,k):
                p=(a,)+t+(b,)
                if not all(e in edges for e in zip(p,p[1:])):continue
                used=[edges[e] for e in zip(p,p[1:])];u=sum(r["units"] for r in used)
                if u<=x["budget"]:paths.append((sum(r["cost"] for r in used),u,len(p),p))
    path=dict(feasible=False,cost_decimal=None,units=None,nodes=None)
    if paths:
        c,u,_,p=min(paths);path=dict(feasible=True,cost_decimal=str(c),units=u,nodes=list(p))
    n=x["slot_count"];versions=[(None,tuple((0,i) for i in range(n)),n)]
    for i,r in enumerate(x["versions"],1):
        prev=versions[r["parent"]][1];selected=set(r["slots"])
        versions.append((r["parent"],tuple((i,j) if j in selected else v for j,v in enumerate(prev)),len(selected)))
    # IDs are sorted unique creation version then slot; independent persistent tuples.
    counter=Counter(b for _,v,_ in versions for b in v);indices={v:i for i,v in enumerate(sorted(counter))}
    blocks=dict(versions=[dict(version=i,parent=p,blocks=[indices[b] for b in v],new_blocks=c)
                          for i,(p,v,c) in enumerate(versions)],unique_blocks=len(counter),
                shared_blocks=sum(v>1 for v in counter.values()),logical_block_references=sum(counter.values()))
    dur=x["durations"];total=sum(dur);pred=[(a["from"],a["to"]) for a in x["schedule_arcs"]];plans=[]
    for s in product(*(range(total-d+1) for d in dur)):
        ends=tuple(a+b for a,b in zip(s,dur));end=max(ends,default=0)
        if any(ends[a]>s[b] for a,b in pred):continue
        if any(sum(a<=tick<b for a,b in zip(s,ends))>x["workers"] for tick in range(end)):continue
        if any(a!=0 and a not in ends for a in s):continue
        plans.append((end,s,ends))
    end,s,ends=min(plans);parallel=dict(makespan=end,jobs=[dict(job=i,start=a,end=b) for i,(a,b) in enumerate(zip(s,ends))])
    acts=x["actions"]
    @lru_cache(None)
    def value(s,h):
        if h==0:return Fraction(0),None
        vals=[]
        for i,a in enumerate(acts):
            if a["state"]!=s:continue
            w=a["weights"];v=a["reward"]+sum(Fraction(c,sum(w))*value(j,h-1)[0] for j,c in enumerate(w))
            vals.append((-v,i))
        v,i=min(vals);return -v,i
    controlled=[]
    for h in range(1,x["policy_horizon"]+1):
        for i in range(x["state_count"]):
            v,j=value(i,h);controlled.append(dict(remaining=h,state=i,action_ordinal=j,value_rational=str(v)))
    # Group independently by taking all arrivals before timer and at most count limit.
    arrivals=x["batch_arrivals"];i=0;groups=[]
    while i<len(arrivals):
        deadline=arrivals[i]+x["timeout"]
        eligible=[j for j in range(i,len(arrivals)) if arrivals[j]<deadline]
        if len(eligible)>=x["batch_size"]:
            k=i+x["batch_size"];t=arrivals[k-1];reason="count"
        elif deadline<x["batch_horizon"]:
            k=i+len(eligible);t=deadline;reason="timeout"
        else:break
        groups.append(dict(first_ordinal=i,count=k-i,dispatch_tick=t,reason=reason,wait_decimal=str(sum(t-v for v in arrivals[i:k]))))
        i=k
    batch=dict(batches=groups,pending_count=len(arrivals)-i)
    records=defaultdict(dict)
    for r in x["barrier_arrivals"]:records[r["barrier"]][r["participant"]]=r["tick"]
    barriers=[]
    for key,arr in records.items():
        missing=sorted(set(range(x["participants"]))-arr.keys())
        release=None if missing else max(arr.values())
        waits=None if missing else [dict(participant=i,wait_decimal=str(release-arr[i])) for i in sorted(arr)]
        barriers.append(dict(barrier=key,observed=len(arr),missing=missing,release=release,waits=waits))
    return dict(path=path,blocks=blocks,parallel=parallel,controlled=controlled,batch=batch,barriers=barriers)
