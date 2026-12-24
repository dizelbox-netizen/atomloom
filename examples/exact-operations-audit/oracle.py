"""Independent finite enumeration and synthetic ledger checks."""
from itertools import combinations,permutations,product

def reference(x):
    weights=x["weights"];n=len(weights);left,right=set(x["left"]),set(x["right"]);all_nodes=set(range(n))
    optional=sorted(all_nodes-left-right);choices=[]
    edges=[(e["left"],e["right"]) for e in x["edges"]]
    for k in range(len(optional)+1):
        for removed in combinations(optional,k):
            reach=set(left)
            allowed=all_nodes-set(removed)
            while True:
                more=reach|{a for a,b in edges if b in reach and a in allowed}|{b for a,b in edges if a in reach and b in allowed}
                if reach==more:break
                reach=more
            if not reach&right:
                choices.append((sum(weights[i] for i in removed),sum(1<<i for i in removed),removed))
    separator=dict(feasible=False,weight_decimal=None,removed=None)
    if choices:
        cost,_,r=min(choices);separator=dict(feasible=True,weight_decimal=str(cost),removed=list(r))
    items=x["items"];sizes=[a["units"] for a in items]
    # Enumerate all placements in the full unshared width before minimizing.
    candidates=[]
    for offsets in product(*(range(sum(sizes)-s+1) for s in sizes)):
        valid=True
        for t in {a["start"] for a in items}:
            occupied=set()
            for i,a in enumerate(items):
                if a["start"]<=t<a["end"]:
                    cells=set(range(offsets[i],offsets[i]+sizes[i]))
                    if cells&occupied:valid=False;break
                    occupied|=cells
            if not valid:break
        if valid:candidates.append((max((a+b for a,b in zip(offsets,sizes)),default=0),offsets))
    width,offsets=min(candidates)
    layout=dict(width=width,placements=[dict(ordinal=i,offset=a) for i,a in enumerate(offsets)])
    states=x["transitions"];h=x["horizon"]
    detection=[]
    poll_state=[]
    for t in x["polls"]:
        i=max(i for i,r in enumerate(states) if r["tick"]<=t)
        poll_state.append((t,i))
    for i,r in enumerate(states):
        if not r["bad"]:continue
        end=states[i+1]["tick"] if i+1<len(states) else h
        bad=next((t for t,k in poll_state if k==i),None)
        good=None if bad is None else next((t for t,k in poll_state if k==i+1),None)
        detection.append(dict(onset=r["tick"],observed_end=end,left_boundary=i==0,right_censored=i+1==len(states),
                         sampled_bad_tick=bad,detection_delay_decimal=None if bad is None else str(bad-r["tick"]),
                         sampled_recovery_tick=good))
    jobs=x["jobs"];start=x["start_tick"];candidates=[]
    for k in range(len(jobs)+1):
        for s in permutations(range(len(jobs)),k):
            t=start;rows=[]
            for i in s:
                j=jobs[i];a=max(t,j["release"]);t=a+j["duration"]
                if t>j["deadline"]:break
                rows.append(dict(job=i,start=a,end=t))
            else:candidates.append((-sum(jobs[i]["reward"] for i in s),t,s,rows))
    cost,finish,_,schedule=min(candidates)
    reward=dict(reward_decimal=str(-cost),finish=finish,schedule=schedule)

    actions=x["actions"];budget=x["capacity"];delta=sum(v["produce"]-v["consume"] for v in actions)
    # Intersect exact per-stage constraints independently, using prefix sums.
    intervals=[(0,budget)]
    for i,a in enumerate(actions):
        before=sum(v["produce"]-v["consume"] for v in actions[:i])
        after=before+a["produce"]-a["consume"]
        intervals.append((a["consume"]-before,budget-after))
    lower=max(v[0] for v in intervals);upper=min(v[1] for v in intervals)
    feasible=delta==0 and lower<=upper
    cycle=dict(net_decimal=str(delta),repeated_feasible=feasible,minimum_initial=lower if feasible else None,
               maximum_initial=upper if feasible else None)
    pred={i:{a["from"] for a in x["arcs"] if a["to"]==i} for i in range(x["nodes"])}
    accepted=set();rows=[]
    for i,v in enumerate(x["events"]):
        missing=pred[v]-accepted;status="duplicate" if v in accepted else ("blocked" if missing else "accepted")
        if status=="accepted":accepted.add(v)
        rows.append(dict(ordinal=i,node=v,status=status,missing_predecessors=sorted(missing)))
    frontier=dict(events=rows,accepted=sorted(accepted),ready=[i for i in pred if i not in accepted and pred[i]<=accepted])
    return dict(separator=separator,layout=layout,detection=detection,schedule=reward,cycle=cycle,frontier=frontier)
