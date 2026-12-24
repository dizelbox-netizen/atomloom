"""Independent bounded references: simple vertex sequences, Cartesian choices, edge deletion BFS and set partitions."""
from itertools import permutations,product,combinations

def commodity(node_count,arcs,commodities):
    lookup={(a['from'],a['to']):i for i,a in enumerate(arcs)}
    alternatives=[]
    for c in commodities:
        intermediate=[i for i in range(node_count) if i not in (c['source'],c['target'])]
        paths=[]
        for length in range(len(intermediate)+1):
            for middle in permutations(intermediate,length):
                path=(c['source'],*middle,c['target'])
                pairs=list(zip(path,path[1:]))
                if all(key in lookup for key in pairs):paths.append((path,[lookup[key] for key in pairs]))
        alternatives.append(paths)
    options=[]
    for chosen in product(*alternatives):
        loads=[0]*len(arcs)
        for c,(_,edges) in zip(commodities,chosen):
            for i in edges:loads[i]+=c['demand']
        if any(v>a['capacity'] for v,a in zip(loads,arcs)):continue
        cost=sum(v*a['unit_cost'] for v,a in zip(loads,arcs))
        options.append((cost,tuple(p for p,_ in chosen),loads))
    if not options:return dict(feasible=False,cost=None,paths=[],arc_loads=[])
    cost,paths,loads=min(options)
    return dict(feasible=True,cost=str(cost),paths=[list(p) for p in paths],arc_loads=loads)

def intervals(resource_count,requests):
    options=[]
    for choice in product(*(range(len(r)) for r in requests)):
        rows=[r[i] for r,i in zip(requests,choice)]
        if any(a['resource']==b['resource'] and max(a['start'],b['start'])<min(a['end'],b['end']) for a,b in combinations(rows,2)):continue
        options.append((sum(x['cost'] for x in rows),choice))
    if not options:return dict(feasible=False,cost=None,choices=[])
    cost,choice=min(options)
    return dict(feasible=True,cost=str(cost),choices=list(choice))

def augment(node_count,base_edges,candidate_edges):
    choices=[]
    def connected(edges,omit):
        found={0};queue=[0]
        for v in queue:
            for i,(a,b) in enumerate(edges):
                if i==omit:continue
                u=b if a==v else a if b==v else None
                if u is not None and u not in found:found.add(u);queue.append(u)
        return len(found)==node_count
    for k in range(len(candidate_edges)+1):
        for selected in combinations(range(len(candidate_edges)),k):
            edges=[(x['left'],x['right']) for x in base_edges]+[(candidate_edges[i]['left'],candidate_edges[i]['right']) for i in selected]
            if connected(edges,None) and all(connected(edges,i) for i in range(len(edges))):
                choices.append((sum(candidate_edges[i]['cost'] for i in selected),selected))
    if not choices:return dict(feasible=False,cost=None,selected=[])
    cost,selected=min(choices)
    return dict(feasible=True,cost=str(cost),selected=list(selected))

def partitions(indices):
    if not indices:yield [];return
    first,*rest=indices
    for k in range(len(rest)+1):
        for extra in combinations(rest,k):
            group=(first,*extra)
            for p in partitions([j for j in rest if j not in extra]):yield [group,*p]

def tree(parents,demands,cut_costs,capacity):
    n=len(parents);edges=[(i,p) for i,p in enumerate(parents) if i!=0];options=[]
    for groups in partitions(list(range(n))):
        if any(sum(demands[i] for i in g)>capacity for g in groups):continue
        component=[None]*n;loads=[];connected=True
        for g in groups:
            # An induced connected subgraph of a tree has |group|-1 edges.
            if sum(a in g and b in g for a,b in edges)!=len(g)-1:connected=False;break
            key=min(g);loads.append(dict(component=key,load=sum(demands[i] for i in g)))
            for i in g:component[i]=key
        if not connected:continue
        cuts=tuple(i for i in range(1,n) if component[i]!=component[parents[i]])
        options.append((sum(cut_costs[i] for i in cuts),cuts,component,loads))
    if not options:return dict(feasible=False,cost=None,cut_children=[],component_for_node=[],loads=[])
    cost,cuts,component,loads=min(options,key=lambda x:(x[0],x[1]))
    return dict(feasible=True,cost=str(cost),cut_children=list(cuts),component_for_node=component,loads=loads)

operations=[
 ('commodity','optimization.minimum_unsplittable_commodity_route_cost_int',commodity,{'node_count':'int64','arcs':'records','commodities':'records'}),
 ('intervals','optimization.minimum_cost_resource_interval_assignment_int',intervals,{'resource_count':'int64','requests':'array'}),
 ('augment','optimization.minimum_cost_two_edge_connected_augmentation_int',augment,{'node_count':'int64','base_edges':'records','candidate_edges':'records'}),
 ('tree','optimization.minimum_cost_capacity_tree_partition_int',tree,{'parents':'array','demands':'array','cut_costs':'array','capacity':'int64'}),
]
def oracle(d):
    return {name:fn(**{k:d[f'{name}_{k}'] for k in ports}) for name,_,fn,ports in operations}
