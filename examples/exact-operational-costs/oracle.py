"""Independent finite exact cost oracles and event ledger checks."""
from itertools import permutations,product
from collections import defaultdict

def reference(x):
    n=x["node_count"];edges=x["edges"]
    cost,p=min((sum(e["weight"]*abs(p.index(e["left"])-p.index(e["right"])) for e in edges),p)
               for p in permutations(range(n)))
    arrangement=dict(cost_decimal=str(cost),order=list(p))
    w,L=x["weights"],x["max_length"];plans=[]
    for p in product(range(1,L+1),repeat=len(w)):
        if sum(1<<(L-i) for i in p)<=1<<L:plans.append((sum(a*b for a,b in zip(w,p)),p))
    prefix=dict(feasible=False,cost_decimal=None,lengths=None)
    if plans:
        cost,p=min(plans);prefix=dict(feasible=True,cost_decimal=str(cost),lengths=list(p))
    ranges=x["ranges"];budget=x["extra_budget"]
    gaps=[b["start"]-a["end"] for a,b in zip(ranges,ranges[1:])]
    plans=[]
    for p in product((False,True),repeat=len(gaps)):
        cost=sum(g for g,b in zip(gaps,p) if b)
        if cost<=budget:plans.append((-sum(p),cost,p))
    optimum=min(plans)[:2]
    order=sorted(range(len(gaps)),key=lambda i:(gaps[i],i));chosen=set();cost=0
    for i in order:
        if cost+gaps[i]<=budget:chosen.add(i);cost+=gaps[i]
    assert (-len(chosen),cost)==optimum
    extents=[]
    for i,r in enumerate(ranges):
        if i-1 in chosen:extents[-1]["end"]=r["end"]
        else:extents.append(r.copy())
    read=dict(overread=cost,extents=extents)
    balance=defaultdict(int);peak=defaultdict(int);events=[]
    for i,r in enumerate(x["events"]):
        k,v=r["key"],r["delta"];before=balance[k];after=before+v;state="accepted";transition="none"
        if after<0:state="underflow_refused";after=before
        elif before==0 and after>0:transition="zero_to_positive"
        elif before>0 and after==0:transition="positive_to_zero"
        balance[k]=after;peak[k]=max(peak[k],after)
        events.append(dict(ordinal=i,status=state,transition=transition,balance_decimal=str(after)))
    references=dict(events=events,summary=[dict(key=k,balance_decimal=str(v),peak_decimal=str(peak[k])) for k,v in balance.items()])
    arcs=x["arcs"];trails=[]
    for p in permutations(range(len(arcs))):
        if not p:break
        if all(arcs[a]["to"]==arcs[b]["from"] for a,b in zip(p,p[1:])):
            trails.append((arcs[p[0]]["from"],p))
    trail=dict(feasible=False,start=None,arc_ordinals=None)
    if not arcs:trail=dict(feasible=True,start=None,arc_ordinals=[])
    elif trails:
        # Hierholzer with ascending edge ordinals emits the lex-first trail from smallest feasible start.
        start,p=min(trails)
        trail=dict(feasible=True,start=start,arc_ordinals=list(p))
    stock=x["initial"];cap=x["capacity"];overflow=underflow=0;rows=[]
    for i,v in enumerate(x["deltas"]):
        requested=stock+v;next_stock=max(0,min(cap,requested))
        over=max(0,requested-cap);under=max(0,-requested);overflow+=over;underflow+=under
        rows.append(dict(ordinal=i,applied=next_stock-stock,stock=next_stock,unapplied_magnitude_decimal=str(over+under)))
        stock=next_stock
    clipping=dict(final=stock,overflow_decimal=str(overflow),underflow_decimal=str(underflow),rows=rows)
    return dict(arrangement=arrangement,prefix=prefix,extents=read,references=references,trail=trail,clipping=clipping)
