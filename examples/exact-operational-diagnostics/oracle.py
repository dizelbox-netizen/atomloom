"""Enumerate tiny designs and graph worlds; canonical nested tuples for trees."""
from itertools import combinations,product
from collections import Counter

def reference(x):
    rows=x["rows"];n=len(rows);k=x["treated"];candidates=[]
    for s in combinations(range(n),k):
        # Exact treatment/control mean differences share denominator k*(n-k).
        imbalance=[abs((n-k)*sum(rows[i][v] for i in s)-k*sum(r[v] for i,r in enumerate(rows) if i not in s))
                   for v in ("a","b")]
        if imbalance[0]<=x["bound_a"] and imbalance[1]<=x["bound_b"]:candidates.append((sum(1<<i for i in s),s))
    balance=dict(count=len(candidates),treated_ordinals=list(min(candidates)[1]) if candidates else None)
    inversion=[]
    for i,w in enumerate(x["waits"]):
        pieces=[max(0,min(r["end"],w["end"])-max(r["start"],w["start"])) for r in x["running"]
                if w["owner_priority"]<r["priority"]<w["waiter_priority"]]
        inversion.append(dict(wait_ordinal=i,lower_priority_owner=w["owner_priority"]<w["waiter_priority"],
                             wait_ticks_decimal=str(w["end"]-w["start"]),intermediate_run_ticks_decimal=str(sum(pieces)),
                             intersections=sum(p>0 for p in pieces)))
    edges=set();queries=[]
    for i,e in enumerate(x["events"]):
        a,b=e["left"],e["right"];edge=tuple(sorted((a,b)));kind=e["kind"]
        if kind=="add":edges.add(edge)
        elif kind=="remove":edges.remove(edge)
        else:
            # Enumerate cuts: disconnected iff some separator partition cuts no edge.
            n=x["node_count"]
            disconnected=any(mask&(1<<a) and not mask&(1<<b) and
                             all(bool(mask&(1<<u))==bool(mask&(1<<v)) for u,v in edges) for mask in range(1<<n))
            queries.append(dict(ordinal=i,connected=not disconnected))
    connectivity=dict(queries=queries,final_edge_count=len(edges))
    a,b=x["left_weights"],x["right_weights"];covers=[]
    for i in product((0,1),repeat=len(a)):
        for j in product((0,1),repeat=len(b)):
            if all(i[e["left"]] or j[e["right"]] for e in x["edges"]):
                left=[k for k,v in enumerate(i) if v];right=[k for k,v in enumerate(j) if v]
                covers.append((sum(a[k] for k in left)+sum(b[k] for k in right),sum(1<<k for k in left),sum(1<<k for k in right),left,right))
    score,_,_,left,right=min(covers);cover=dict(weight_decimal=str(score),left=left,right=right)
    def shapes(tree):
        def visit(i):return (tree[i]["label"],tuple(sorted(visit(j) for j,v in enumerate(tree) if v["parent"]==i)))
        return [visit(i) for i in range(len(tree))]
    a,b=shapes(x["first_tree"]),shapes(x["second_tree"]);ca,cb=Counter(a),Counter(b);shared=[]
    def size(v):return 1+sum(size(c) for c in v[1])
    for v in dict.fromkeys(a):
        if cb[v]:shared.append(dict(first_ordinal=a.index(v),second_ordinal=b.index(v),nodes=size(v),first_count=ca[v],second_count=cb[v]))
    seqs=[x["first"],x["second"],x["third"]];alphabet=sorted(set(v for s in seqs for v in s))
    def subseq(a,b):
        it=iter(b)
        return all(any(v==w for w in it) for v in a)
    result=None
    for k in range(sum(map(len,seqs))+1):
        result=next((p for p in product(alphabet,repeat=k) if all(subseq(a,p) for a in seqs)),None)
        if result is not None:break
    return dict(balance=balance,inversion=inversion,connectivity=connectivity,cover=cover,subtrees=shared,
                supersequence=dict(length=len(result),tokens=list(result)))
