# Exact bounded planning wave 48

Four independent pure optimization contracts for synthetic planning.
These operations calculate on explicitly supplied values and do not
move data, reserve time, change connectivity, send messages or dispatch
work. All objective costs are exact widened integers returned as
canonical decimal strings; ties use explicit deterministic witnesses.
Malformed inputs, caps and cancellation refuse the whole invocation
without partial results. No probability, real operational reliability,
or deployment claim is made.

## Unsplittable shared-capacity commodity routes

`optimization.minimum_unsplittable_commodity_route_cost_int@1.0.0`
inputs: node_count (1..5), arcs (records, at most 20, distinct directed
edges `{from,to,capacity,unit_cost}`, no self-loops), commodities
(records, at most 4, `{source,target,demand}`). Vertex IDs are zero-based.
Arc capacity and unit_cost are nonnegative int64; commodity demand is
strictly positive, endpoints distinct. Repeated commodities are allowed
as distinct demands. Each commodity is routed on one simple directed
path; the sum of demands across a shared arc cannot exceed its capacity.
Minimize sum of demand × summed unit_cost on each path.
Returns `{feasible,cost,paths,arc_loads}`; paths are vertex index arrays
in original commodity order, arc_loads int64 in original arc order.
Infeasible returns null cost and empty paths/loads. Empty commodities
produce zero cost, empty paths, and zero arc loads. Ties choose
lexicographically smallest list of paths. At most 16 simple paths
per endpoint pair, ≤16⁴ combinations, residual capacity arithmetic
cannot overflow. Zero-cost arcs and zero capacity are allowed.
This is unsplittable abstract data/resource allocation with shared
capacities, not actual network routing or traffic execution.

## Resource interval assignment

`optimization.minimum_cost_resource_interval_assignment_int@1.0.0`
inputs resource_count (0..12), requests (array, at most seven arrays
of at most six option objects, each closed
`{resource,start,end,cost}`). Resource index is zero-based; ticks
and cost signed int64; start < end defines a half-open nonempty
interval. Exactly one alternative per request, no two chosen
intervals overlap on the same resource. Touching endpoints are legal.
Returns `{feasible,cost,choices}` where choices are original alternative
indices in request order; infeasible null cost and empty choices.
An empty request list is feasible at zero cost; a request with no
alternatives is valid but infeasible. Equal costs select the
lexicographically smallest index vector. Exhaustive bounded
enumeration ≤6⁷, no time-difference arithmetic. This is a toy
appointment/resource assignment problem, not a scheduling action.

## Single-edge-resilient network augmentation

`optimization.minimum_cost_two_edge_connected_augmentation_int@1.0.0`
inputs node_count (1..12), base_edges records
`{left,right}` (≤66), candidate_edges records `{left,right,cost}`
(≤15). All edges are simple undirected, zero-based distinct endpoints;
duplicate unordered pairs within or across base/candidates are invalid.
Candidate costs nonnegative int64. Select a subset of optional edges
such that the resulting graph is connected and remains connected
after deleting any single one of its edges. Minimize exact sum of
selected costs. Returns `{feasible,cost,selected}` where selected is
the sorted original candidate ordinals. Ties choose lexicographically
smallest sorted set; zero-cost edges can appear in the smallest
equal-cost witness. Single-node empty graph is feasible at zero cost.
Disconnected base is allowed; if no valid augmentation exists return
null cost and empty selected array. ≤2¹⁵ subset checks with bridge
detection and connectedness, cancellation each iteration/DFS.
Abstract hypothetical service topology only. No actual infrastructure
inspection, modification, security conclusion, or failure prediction.

## Capacity-constrained tree partition

`optimization.minimum_cost_capacity_tree_partition_int@1.0.0` accepts
parents, demands and cut_costs arrays of equal length 1..17, and
nonnegative int64 capacity. Node 0 is the unique root, parents[0]=-1,
cut_costs[0]=0; all others have a valid different parent and must reach
root without cycles (parent ordinals need not precede children).
Demands and cut costs nonnegative int64. Remove some parent edges so
each resulting connected component has total demand ≤capacity;
minimize exact total cut cost. Returns
`{feasible,cost,cut_children,component_for_node,loads}`: cut_children
sorted original child ordinals, component_for_node least original
node ordinal of each node's component, loads array of
`{component,load}` in ascending component order. Infeasible null
cost and empty outputs. Ties choose lexicographically smallest sorted
cut_children; zero demands/costs allowed. ≤2¹⁶ cut sets, load
accumulation checks capacity before each addition. Useful for
contiguous work-package decomposition, not actual task assignment.

See [editable synthetic example](../examples/exact-operational-wave48/README.md)
and the independent Python checker. It enumerates simple vertex
sequences/Cartesian paths, interval choices with pairwise overlap
tests, optional-link subsets with edge deletion BFS, and small
set partitions with induced connectivity, separately from the
native implementations.
