"""Independent tiny subset/permutation enumerators, not scalable solvers."""
from itertools import combinations, permutations, product


def subsets(n):
    for k in range(n+1):
        yield from combinations(range(n),k)


def mask(s):
    return sum(2**i for i in s)


def reference(x):
    sets=x["sets"]
    covers=[(sum(sets[i]["cost"] for i in s),len(s),mask(s),s) for s in subsets(len(sets))
            if all(sum(j in sets[i]["targets"] for i in s)>=qty
                   for j,qty in enumerate(x["requirements"]))]
    cover=dict(feasible=False,cost_decimal=None,selected=None)
    if covers:
        cost,_,_,s=min(covers)
        cover=dict(feasible=True,cost_decimal=str(cost),selected=list(s))

    l,r=x["left"],x["right"]
    choices=[[-1]+[j for j in p if i in r[j]] for i,p in enumerate(l)]
    ranks=lambda row,j: row.index(j) if j>=0 else len(row)
    stable=[]
    for s in product(*choices):
        assigned=[j for j in s if j>=0]
        if len(set(assigned))!=len(assigned):continue
        if any(ranks(p,j)<ranks(p,s[i]) and
               (j not in assigned or ranks(r[j],i)<ranks(r[j],s.index(j)))
               for i,p in enumerate(l) for j in choices[i] if j>=0):continue
        stable.append(s)
    # The proposer-optimal stable assignment weakly dominates every stable assignment.
    best=next(s for s in stable if all(all(ranks(l[i],j)<=ranks(l[i],k)
              for i,(j,k) in enumerate(zip(s,t))) for t in stable))
    matching=[dict(left=i,right=j if j>=0 else None) for i,j in enumerate(best)]

    ss=x["stations"]; feasible=[]
    for s in subsets(len(ss)):
        reach=x["initial"]
        for i in s:
            if ss[i]["tick"]>reach:break
            reach+=ss[i]["fuel"]
        else:
            if reach>=x["target"]:feasible.append(s)
    fuel=dict(reachable=False,selected=None)
    if feasible:
        stops=min(map(len,feasible))
        opt=[s for s in feasible if len(s)==stops]
        # Demo never depends on the documented greedy tie witness.
        assert len(opt)==1
        fuel=dict(reachable=True,selected=list(opt[0]))

    spans=[]; stack=[]
    for e in x["events"]:
        if e["kind"]=="enter":
            i=len(spans); spans.append([e["tick"],None,stack[-1] if stack else None])
            stack.append(i)
        else:spans[stack.pop()][1]=e["tick"]
    trace=[]
    for i,(a,b,_) in enumerate(spans):
        direct=sum(d-c for c,d,parent in spans if parent==i)
        trace.append(dict(ordinal=i,inclusive_decimal=str(b-a),exclusive_decimal=str(b-a-direct)))

    matrix=x["matrix"]
    plans=[(max((matrix[i][j] for i,j in enumerate(s)),default=None),s)
           for s in permutations(range(len(matrix))) if all(matrix[i][j] is not None for i,j in enumerate(s))]
    assign=dict(feasible=False,maximum=None,assignment=None)
    if plans:
        maximum,s=min(plans)
        assign=dict(feasible=True,maximum=maximum,assignment=list(s))

    nodes=x["nodes"]
    candidates=[(-sum(nodes[i]["weight"] for i in s),mask(s),s)
                for s in combinations(range(len(nodes)),x["count"])
                if all(i==0 or nodes[i]["parent"] in s for i in s)]
    negative,_,s=min(candidates)
    return dict(cover=cover,stable=matching,fuel=fuel,trace=trace,assignment=assign,
        pruning=dict(weight_decimal=str(-negative),selected=list(s)))
