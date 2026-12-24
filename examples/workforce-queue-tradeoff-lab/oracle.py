"""Independent exhaustive ordered roster enumeration; synthetic tiny inputs only."""
from itertools import product

def roster(costs,limits):
    n=len(costs)
    plans=[]
    for assigned in product(range(len(limits)),repeat=n):
        if any(a==b for a,b in zip(assigned,assigned[1:])):continue
        if any(assigned.count(i)>limit for i,limit in enumerate(limits)):continue
        selected=[row[i] for row,i in zip(costs,assigned)]
        if any(v is None for v in selected):continue
        plans.append((sum(selected),assigned))
    if not plans:return dict(feasible=False,cost=None,workers=[])
    cost,assigned=min(plans)
    return dict(feasible=True,cost=str(cost),workers=list(assigned))

def paired(a,b):
    return [dict(left=x,right=y) for x,y in zip(a,b)]

def oracle(d):
    tasks=d['task_ids'];options=[]
    for s in sorted(d['scenarios'],key=lambda x:x['id']):
        workers=s['worker_ids']
        normal=roster(s['normal_costs'],s['normal_max_shifts'])
        stress=roster(s['stress_costs'],s['stress_max_shifts'])
        row=dict(id=s['id'],worker_ids=workers,fixed_cost=s['fixed_cost'],
          normal_capacity=paired(workers,s['normal_max_shifts']),stress_capacity=paired(workers,s['stress_max_shifts']),
          normal_roster=normal,stress_roster=stress,
          normal_assignments=paired(tasks,normal['workers']) if normal['feasible'] else [],
          stress_assignments=paired(tasks,stress['workers']) if stress['feasible'] else [],
          normal_unassigned=[] if normal['feasible'] else tasks,
          stress_unassigned=[] if stress['feasible'] else tasks,
          robust_feasible=normal['feasible'] and stress['feasible'])
        options.append(row)
    robust=[]
    for row in options:
        if not row['robust_feasible']:continue
        normal=int(row['normal_roster']['cost']);stress=int(row['stress_roster']['cost'])
        robust.append(dict(row,normal_cost=normal,stress_cost=stress,worst_cost=max(normal,stress),worst_total=row['fixed_cost']+max(normal,stress)))
    infeasible=[r for r in options if not r['robust_feasible']]
    def frontier(rows):
        return [row for row in rows if not any(q['fixed_cost']<=row['fixed_cost'] and q['worst_cost']<=row['worst_cost'] and (q['fixed_cost']<row['fixed_cost'] or q['worst_cost']<row['worst_cost']) for q in rows)]
    eligible=[r for r in robust if r['fixed_cost']<=d['fixed_budget'] and r['worst_total']<=d['worst_total_budget']]
    shortlist=frontier(eligible)
    return dict(options=options,robust_feasible=robust,infeasible=infeasible,frontier=frontier(robust),eligible=eligible,shortlist=shortlist,shortlist_count=len(shortlist),decision='review_recourse_shortlist' if shortlist else 'abstain_no_eligible_option')
