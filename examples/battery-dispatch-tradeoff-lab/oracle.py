"""Independent exact enumeration of full discrete state histories."""
from itertools import product

def oracle(d):
    options=[]
    for s in sorted(d['scenarios'],key=lambda s:s['id']):
        cap,rate=s['capacity'],s['max_change']
        q,p=d['demand'],d['prices']
        initial,terminal=d['initial'],d['terminal']
        n=len(q)
        choices=[]
        if n==0:
            if initial==terminal:choices=[(0,(initial,),[])]
        else:
            for internal in product(range(cap+1),repeat=n-1):
                states=(initial,*internal,terminal)
                changes=[b-a for a,b in zip(states,states[1:])]
                purchased=[v+c for v,c in zip(q,changes)]
                if all(abs(c)<=rate for c in changes) and all(v>=0 for v in purchased):
                    choices.append((sum(v*t for v,t in zip(purchased,p)),states,purchased))
        best=min(choices) if choices else None
        row=dict(id=s['id'],capacity=cap,max_change=rate,fixed_cost=s['fixed_cost'],
                 feasible=best is not None,cost=str(best[0]) if best else None,
                 states=list(best[1]) if best else [],purchased=list(map(str,best[2])) if best else [])
        options.append(row)
    feasible=[dict(x,operating_cost=int(x['cost']),total_cost=x['fixed_cost']+int(x['cost'])) for x in options if x['feasible']]
    infeasible=[x for x in options if not x['feasible']]
    def frontier(rows):
        return [r for r in rows if not any(a['fixed_cost']<=r['fixed_cost'] and a['operating_cost']<=r['operating_cost'] and (a['fixed_cost']<r['fixed_cost'] or a['operating_cost']<r['operating_cost']) for a in rows)]
    eligible=[r for r in feasible if r['fixed_cost']<=d['fixed_budget'] and r['total_cost']<=d['total_budget']]
    shortlist=frontier(eligible)
    return dict(options=options,feasible=feasible,infeasible=infeasible,frontier=frontier(feasible),eligible=eligible,shortlist=shortlist,shortlist_count=len(shortlist),decision='review_shortlist' if shortlist else 'abstain_no_eligible_option')
