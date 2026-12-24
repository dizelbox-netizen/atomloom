"""Independent set partitions and closed-route order enumeration on tiny synthetic cases."""
from itertools import combinations,permutations,product

def partitions(indices):
    if not indices:
        yield [];return
    first,*tail=indices
    for k in range(len(tail)+1):
        for others in combinations(tail,k):
            group=(first,*others)
            rest=[x for x in tail if x not in others]
            for p in partitions(rest):yield [group,*p]

def routes(demands,costs,capacity,vehicle_count):
    choices=[]
    for p in partitions(list(range(len(demands)))):
        if len(p)>vehicle_count or any(sum(demands[i] for i in group)>capacity for group in p):continue
        # Enumerate independently: unlabeled customer partitions, all inner
        # visit orders and all group orders, not native permutation/cut traversal.
        for ordered in product(*(list(permutations(group)) for group in p)):
            for candidate in permutations(ordered):
                units=0;mask=0;pos=0;flat=[]
                for route in candidate:
                    nodes=(0,*(i+1 for i in route),0)
                    units+=sum(costs[a][b] for a,b in zip(nodes,nodes[1:]))
                    flat.extend(route);pos+=len(route)
                    if pos<len(demands):mask|=1<<(pos-1)
                choices.append((units,tuple(flat),mask,candidate))
    if not choices:return dict(feasible=False,cost=None,routes=[])
    units,_,_,candidate=min(choices)
    return dict(feasible=True,cost=str(units),routes=[list(r) for r in candidate])

def oracle(d):
    labels=d['customer_ids'];options=[]
    for s in sorted(d['scenarios'],key=lambda x:x['id']):
        r=routes(d['demands'],d['costs'],s['capacity'],s['vehicle_count'])
        fixed=s['vehicle_count']*s['reservation_per_vehicle']+s['mobilization']
        options.append(dict(r,**{k:s[k] for k in ('id','capacity','vehicle_count','reservation_per_vehicle','mobilization','cost_per_route_unit')},fixed_cost=fixed,unserved=[] if r['feasible'] else labels))
    feasible=[]
    for row in options:
        if not row['feasible']:continue
        units=int(row['cost']);operating=units*row['cost_per_route_unit']
        feasible.append(dict(row,route_units=units,operating_cost=operating,total_cost=row['fixed_cost']+operating))
    infeasible=[r for r in options if not r['feasible']]
    objectives=('fixed_cost','operating_cost','route_units')
    def frontier(rows):
        return [r for r in rows if not any(all(q[k]<=r[k] for k in objectives) and any(q[k]<r[k] for k in objectives) for q in rows)]
    eligible=[r for r in feasible if r['fixed_cost']<=d['fixed_budget'] and r['total_cost']<=d['total_budget'] and r['route_units']<=d['max_route_units']]
    shortlist=frontier(eligible)
    return dict(customer_demands=[dict(left=l,right=q) for l,q in zip(labels,d['demands'])],options=options,feasible=feasible,infeasible=infeasible,frontier=frontier(feasible),eligible=eligible,shortlist=shortlist,shortlist_count=len(shortlist),decision='review_distribution_shortlist' if shortlist else 'abstain_no_eligible_option')
