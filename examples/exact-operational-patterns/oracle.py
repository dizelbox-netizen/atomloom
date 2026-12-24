"""Independent tiny enumeration and exact rational comparisons."""
from itertools import product,permutations,groupby
from fractions import Fraction

def reference(x):
    t=x["tokens"];repeats=[(-n,i,j) for i in range(len(t)) for j in range(i+1,len(t))
                          for n in range(1,min(j-i,len(t)-j)+1) if t[i:i+n]==t[j:j+n]]
    repeat=dict(length=0,starts=None)
    if repeats:
        score,i,j=min(repeats);repeat=dict(length=-score,starts=dict(first=i,second=j))
    costs=x["costs"];plans=[]
    for s in product((False,True),repeat=len(costs)):
        if all(x["min_run"]<=len(list(g))<=x["max_run"] for _,g in groupby(s)):
            plans.append((sum(c["one" if b else "zero"] for b,c in zip(s,costs)),s))
    binary=dict(feasible=False,penalty_decimal=None,values=None)
    if plans:
        cost,s=min(plans);binary=dict(feasible=True,penalty_decimal=str(cost),values=list(s))
    nodes=x["nodes"];arcs={(r["from"],r["to"]) for r in x["arcs"]}
    candidates=[]
    for k in range(1,len(nodes)+1):
        for p in permutations(range(len(nodes)),k):
            if len({nodes[i]["label"] for i in p})==k and all(e in arcs for e in zip(p,p[1:])):
                candidates.append((-sum(nodes[i]["weight"] for i in p),p))
    path=dict(weight_decimal=None,path=None)
    if candidates:
        cost,p=min(candidates);path=dict(weight_decimal=str(-cost),path=list(p))
    shares=[]
    for i,r in enumerate(x["rows"]):
        a=Fraction(r["a"],x["capacity_a"]);b=Fraction(r["b"],x["capacity_b"])
        axis="both" if a==b else "a" if a>b else "b"
        shares.append(dict(ordinal=i,a_rational=str(a),b_rational=str(b),dominant_axis=axis,
                           dominant_rational=str(max(a,b))))
    ratio=[]
    for i,(a,b) in enumerate(zip(x["bins"],x["bins"][1:])):
        sign=None;cross=None
        if any(a.values()) and any(b.values()):
            def value(r):return Fraction(r["observed"],r["reference"]) if r["reference"] else float("inf")
            u,v=value(a),value(b);sign=int(v>u)-int(v<u)
            cross=str(b["observed"]*a["reference"]-a["observed"]*b["reference"])
        ratio.append(dict(left=i,right=i+1,sign=sign,cross_decimal=cross))
    grid=x["grid"];w=len(grid[0]);h=len(grid)
    paths=[]
    for moves in product((0,1),repeat=w+h-2):
        if moves.count(0)!=w-1:continue
        y=j=0;p=[(y,j)]
        for m in moves:
            if m==0:j+=1
            else:y+=1
            p.append((y,j))
        vals=[grid[a][b] for a,b in p]
        if None not in vals:paths.append((sum(vals),moves,p))
    result=dict(reachable=False,cost_decimal=None,optimal_paths_decimal="0",path=None)
    if paths:
        cost,_,p=min(paths);count=sum(v[0]==cost for v in paths)
        result=dict(reachable=True,cost_decimal=str(cost),optimal_paths_decimal=str(count),
                    path=[dict(row=i,column=j) for i,j in p])
    return dict(repeat=repeat,binary=binary,path=path,shares=shares,ratio=ratio,grid=result)
