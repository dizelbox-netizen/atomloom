"""Independent small enumeration and interval/data oracles."""
from itertools import combinations, permutations, product
from fractions import Fraction


def bitvalue(s):
    return sum(1<<i for i in s)


def reference(x):
    steps=x["steps"]
    def restart_cost(s):
        return sum(step["failure_weight"]*sum(t["cost"] for t in steps[
            max((j for j in s if j<=i),default=-1)+1:i+1]) for i,step in enumerate(steps))
    cost,_,chosen=min((restart_cost(s),bitvalue(s),s) for s in combinations(range(len(steps)),x["checkpoints"]))
    restart=dict(cost_decimal=str(cost),after_step_ordinals=list(chosen))

    signatures=x["signatures"]; width=len(signatures[0]); nodes=[]
    # Enumerate actual complete candidate decision trees for the deliberately tiny oracle.
    def trees(indices):
        if len(indices)==1:
            yield (0,-1,indices[0],None,None)
            return
        for j in range(width):
            a=[i for i in indices if not signatures[i][j]]
            b=[i for i in indices if signatures[i][j]]
            if not a or not b:continue
            # Each child is itself optimal with smallest probe tie.
            a=min(trees(a),key=lambda t:t[:2],default=None)
            b=min(trees(b),key=lambda t:t[:2],default=None)
            if a is not None and b is not None:yield (1+max(a[0],b[0]),j,None,a,b)
    root=min(trees(list(range(len(signatures)))),key=lambda t:t[:2],default=None)
    def emit(t):
        n=len(nodes)
        row=dict(ordinal=n,candidate=t[2],probe=None if t[1]<0 else t[1],false_child=None,true_child=None)
        nodes.append(row)
        if t[1]>=0:
            row.update(false_child=emit(t[3]),true_child=emit(t[4]))
        return n
    if root is not None:emit(root)
    probe=dict(distinguishable=root is not None,worst_depth=None if root is None else root[0],
               nodes=None if root is None else nodes)

    points=x["points"]; convexity=[]
    for i,(a,b,c) in enumerate(zip(points,points[1:],points[2:]),1):
        dx=b["tick"]-a["tick"];dy=c["tick"]-b["tick"]
        delta=Fraction(c["value"]-b["value"],dy)-Fraction(b["value"]-a["value"],dx)
        sign=int(delta>0)-int(delta<0)
        cross=delta*dx*dy
        assert cross.denominator==1
        convexity.append(dict(middle_ordinal=i,sign=sign,cross_decimal=str(cross)))

    parents=x["parents"];n=len(parents)
    def path(i):
        while i>=0:
            yield i
            i=parents[i]
    ancestors=[set(path(i)) for i in range(n)]
    radius,_,s=min((max(min(len(ancestors[i]^ancestors[j]) for j in s) for i in range(n)),bitvalue(s),s)
                   for s in combinations(range(n),x["count"]))
    centers=dict(radius=radius,centers=list(s))

    conflicts=[]
    for i,j in combinations(range(len(x["operations"])),2):
        a,b=x["operations"][i],x["operations"][j]
        if a["stage"]!=b["stage"]:continue
        r1,w1,r2,w2=(set(t[k]) for t,k in ((a,"reads"),(a,"writes"),(b,"reads"),(b,"writes")))
        danger=w1&(r2|w2) | w2&r1
        if danger:conflicts.append(dict(left=i,right=j,conflicts=len(danger),both_write=len(w1&w2)))

    actions=x["actions"]
    def stock_needed(s):
        # Prefix requirement independently constructed as cumulative costs minus prior proceeds.
        return max([0]+[sum(actions[j]["consume"] for j in s[:i+1])-
                        sum(actions[j]["produce"] for j in s[:i]) for i in range(len(s))])
    n=len(actions)
    minimum=min(stock_needed(s) for s in permutations(range(n)))
    order=sorted(range(n),key=lambda i:(0,actions[i]["consume"],i) if actions[i]["consume"]<=actions[i]["produce"]
                 else (1,-actions[i]["produce"],i))
    assert stock_needed(order)==minimum
    return dict(restart=restart,probe=probe,convexity=convexity,centers=centers,conflicts=conflicts,
                stock=dict(minimum_decimal=str(minimum),order=order))
