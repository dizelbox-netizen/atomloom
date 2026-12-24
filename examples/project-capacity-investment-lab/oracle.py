"""Independent direct enumeration of all start vectors and pairwise dominance."""
from itertools import product

def oracle(d):
    tasks=d['tasks'];h=d['horizon']
    options=[]
    for s in sorted(d['scenarios'],key=lambda s:s['id']):
        cap=s['capacity'];fee=s['mobilization']
        candidates=[]
        for starts in product(*(range(max(0,h-t['duration']+1)) for t in tasks)):
            ends=[a+t['duration'] for a,t in zip(starts,tasks)]
            if any(ends[p]>starts[i] for i,t in enumerate(tasks) for p in t['predecessors']):continue
            # Independently sum active tasks at each tick, not the native incremental usage array.
            if any(sum(t['demand'] for i,t in enumerate(tasks) if starts[i]<=tick<ends[i])>cap for tick in range(h)):continue
            candidates.append((max(ends,default=0),starts))
        result=min(candidates) if candidates else None
        options.append(dict(id=s['id'],capacity=cap,mobilization=fee,investment=cap*d['capacity_rate']+fee,feasible=result is not None,makespan=result[0] if result else None,starts=list(result[1]) if result else []))
    feasible=[r for r in options if r['feasible']]
    infeasible=[r for r in options if not r['feasible']]
    def pareto(rows):
        return [x for x in rows if not any(y['makespan']<=x['makespan'] and y['investment']<=x['investment'] and (y['makespan']<x['makespan'] or y['investment']<x['investment']) for y in rows)]
    eligible=[r for r in feasible if r['makespan']<=d['deadline'] and r['investment']<=d['budget']]
    shortlist=pareto(eligible)
    return dict(options=options,feasible=feasible,infeasible=infeasible,frontier=pareto(feasible),eligible=eligible,shortlist=shortlist,shortlist_count=len(shortlist),decision='review_shortlist' if shortlist else 'abstain_no_eligible_option')
