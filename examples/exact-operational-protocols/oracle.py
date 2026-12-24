"""Independent exact finite enumeration and explicit synthetic protocol model."""
from itertools import product,combinations
from collections import defaultdict,deque

def reference(x):
    arcs=x["arcs"];candidates=[]
    for p in product(range(len(arcs)),repeat=x["hops"]):
        node=x["source"];route=[node]
        for i in p:
            if arcs[i]["from"]!=node:break
            node=arcs[i]["to"];route.append(node)
        else:
            if node==x["target"]:candidates.append((sum(arcs[i]["cost"] for i in p),p,route))
    walk=dict(feasible=False,cost_decimal=None,nodes=None,arc_ordinals=None)
    if candidates:
        cost,p,route=min(candidates);walk=dict(feasible=True,cost_decimal=str(cost),nodes=route,arc_ordinals=list(p))
    n=x["participants"];transactions={};events=[]
    for i,e in enumerate(x["events"]):
        tx,p,k=e["transaction"],e["participant"],e["kind"]
        s=transactions.setdefault(tx,dict(prepared=set(),yes=set(),no=set(),applied=set(),decision="undecided",invalid=0))
        votes=s["yes"]|s["no"];undecided=s["decision"]=="undecided";status="accepted"
        if k=="prepare":
            if not undecided or p in s["prepared"]:status="invalid_prepare"
            else:s["prepared"].add(p)
        elif k in ("vote_yes","vote_no"):
            if not undecided or p not in s["prepared"] or p in votes:status="invalid_vote"
            else:s[k[5:]].add(p)
        elif k in ("commit","abort"):
            if not undecided:status="duplicate_decision"
            elif k=="commit" and len(s["yes"])!=n:status="commit_without_all_yes"
            else:s["decision"]=k
        elif k.startswith("applied_"):
            if k[8:]!=s["decision"] or p in s["applied"]:status="invalid_application"
            else:s["applied"].add(p)
        if status!="accepted":s["invalid"]+=1
        events.append(dict(ordinal=i,status=status))
    summary=[dict(transaction=t,decision=s["decision"],votes=len(s["yes"]|s["no"]),applications=len(s["applied"]),
                  invalid_events=s["invalid"]) for t,s in transactions.items()]
    commit=dict(events=events,summary=summary)
    # Table-filling equivalence via distinguishability pairs, independent of partition refinement.
    trans=x["dfa_transitions"];accept=x["accepting"];start=x["start"];width=len(trans[0]);seen={start};todo=[start]
    while todo:
        for j in trans[todo.pop()]:
            if j not in seen:seen.add(j);todo.append(j)
    pairs=list(combinations(sorted(seen),2));dist={p for p in pairs if accept[p[0]]!=accept[p[1]]}
    while True:
        d={p for p in pairs if any(tuple(sorted((u,v))) in dist for u,v in zip(trans[p[0]],trans[p[1]]))}
        if d<=dist:break
        dist|=d
    representative={i:min(j for j in seen if tuple(sorted((i,j))) not in dist) for i in seen}
    queue=deque([representative[start]]);ids={representative[start]:0};rows=[];accepting=[]
    while queue:
        i=queue.popleft();row=[]
        for j in trans[i]:
            r=representative[j]
            if r not in ids:ids[r]=len(ids);queue.append(r)
            row.append(ids[r])
        rows.append(row);accepting.append(accept[i])
    dfa=dict(start=0,accepting=accepting,transitions=rows,original_to_minimized=[ids[representative[i]] if i in seen else None for i in range(len(trans))])
    parents,unary,t=x["parents"],x["unary"],x["label_transitions"];candidates=[]
    for p in product(range(len(t)),repeat=len(parents)):
        costs=[unary[i][l] for i,l in enumerate(p)]+[t[p[j]][p[i]] for i,j in enumerate(parents) if j>=0]
        if None not in costs:candidates.append((sum(costs),p))
    if candidates:
        value,p=min(candidates);tree=dict(feasible=True,cost_decimal=str(value),labels=list(p))
    else:tree=dict(feasible=False,cost_decimal=None,labels=None)
    jobs=x["jobs"];remaining=[j["duration"] for j in jobs];ready=deque();waiting=list(range(len(jobs)))
    slices=[];finish={};time=jobs[0]["arrival"] if jobs else 0
    def enqueue():
        while waiting and jobs[waiting[0]]["arrival"]<=time:ready.append(waiting.pop(0))
    while waiting or ready:
        if not ready:time=jobs[waiting[0]]["arrival"]
        enqueue();i=ready.popleft();a=time
        unit=min(remaining[i],jobs[i]["quantum"]);remaining[i]-=unit;time+=unit
        slices.append(dict(job=i,start=a,end=time));enqueue()
        if remaining[i]:ready.append(i)
        else:finish[i]=time
    round_robin=dict(slices=slices,jobs=[dict(job=i,finish=finish[i],wait_decimal=str(finish[i]-j["arrival"]-j["duration"])) for i,j in enumerate(jobs)])
    assignments=[]
    for p in product((False,True),repeat=x["variable_count"]):
        if all(any(p[abs(i)-1]==(i>0) for i in c) for c in x["clauses"]):assignments.append(p)
    cnf=dict(count=len(assignments),first_assignment=list(min(assignments)) if assignments else None)
    return dict(walk=walk,commit=commit,dfa=dfa,tree=tree,round_robin=round_robin,cnf=cnf)
