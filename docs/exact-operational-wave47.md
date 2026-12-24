# Exact operational planning: layout, storage, batching and cycles

Four independently useful operations, each with a bounded integer contract.
All are pure: no data acquisition, physical control, provider interaction,
investment or real operating decision is implied. The supplied editable
example is synthetic.

## Facility layout assignment

`optimization.minimum_quadratic_facility_assignment_int@1.0.0` accepts
`flows` and `distances`, identically sized square arrays of nonnegative
signed-int64 values, up to 8 rows. Each item is assigned one distinct
location. Minimize the exact sum over **all ordered pairs**, including
diagonal entries, of flow(i,j) times distance(location(i),location(j)).
Neither symmetry nor a zero diagonal is required. This is a quadratic
layout objective rather than independent unary assignment costs.
Return `{"cost":"31","locations":[1,0,2]}` for the bundled data;
locations are zero-based and ties pick the lexicographically smallest
assignment. Empty matrices return zero and an empty layout. Big integer
costs are canonical decimal strings. Exhaustive permutation search,
bounded by 8!, checks cancellation without returning partial results.

## Discrete storage dispatch

`optimization.minimum_cost_battery_dispatch_int@1.0.0` accepts arrays
`demand` (nonnegative integer) and `prices` (signed integer), equal
length at most 12; storage capacity and max per-period change are each
integer 0..12. `initial` and `terminal` are integer states in [0,capacity].
A transition from a to b purchases demand+b-a units, must purchase at
least zero (no export), and may change the state by at most max_change.
The model uses unit efficiency, discrete time, fixed demand/prices,
no power loss/degradation or actual hardware controls. It minimizes
the exact sum of purchased units times period price. Dynamic programming
keeps the minimum exact prefix cost for each state, ties choosing the
lexicographically smallest full state vector. Return feasibility, cost
(decimal string or null), states (length T+1), and purchased quantities
(decimal strings) or empty arrays if infeasible. Empty history is
feasible only when initial equals terminal. No hidden clipping.
Negative modeled prices are permitted, but no energy or money transaction
occurs.

## Capacitated incompatibility batches

`optimization.minimum_capacity_incompatible_batches_int@1.0.0` accepts
positive integer `weights` (up to 10), a positive integer `capacity`,
and closed `incompatibilities` records `{left,right}` naming two distinct
zero-based items. Repeated undirected edges, out-of-range items and
malformed records are refused; up to 45 edges. Each item belongs to exactly
one batch, whose total weight cannot exceed capacity and which contains
no prohibited pair. Minimize the number of batches exactly, with canonical
zero-based batch IDs assigned in first-use order and lexicographically
smallest assignment on ties. Return feasibility, batch_count, assignment.
A weight exceeding capacity gives an explicit infeasible record with null
count and empty assignment; invalid weight zero is refused. Empty items
give zero batches. This is not first-fit bin packing or uncapacitated
graph coloring: both constraints must hold. Enumeration of canonical
set partitions is bounded by Bell(10).

## Minimum mean directed cycle

`optimization.minimum_mean_directed_cycle_int@1.0.0` accepts
`node_count` 0..8 and up to 64 closed records `{from,to,cost}`; indices
are zero-based, edge costs signed int64. Self-loops are allowed; duplicate
ordered edges are refused. Inspect all simple directed cycles and minimize
exact mean edge cost. A cycle is reported without repeating its start,
rotated to start at its least index (direction is preserved), with
lexicographically smallest such vector on equal means. Return feasibility,
mean as reduced numerator/positive denominator decimal strings, total
decimal string and cycle, or null mean/total and empty cycle when no
cycle exists. This is a bounded feedback-cycle analysis, not a claim
about executable throughput or causality.

All atoms reject malformed values and declared caps, use widened exact
arithmetic for objectives, preserve deterministic witness order, and
never emit partial outputs on cancellation.
