# Fleet route capacity Lab

Compare explicit fleet-capacity alternatives over a common synthetic
distribution demand and directed depot/customer cost matrix. One
transparent authored formula and equivalent portable JSON expose the
exact route witness, complete-service feasibility, fixed fleet reservation
cost, modeled operating cost, and Pareto/eligibility outputs.

## Open or run

Import a ready Workspace in Studio, inspect the entry and its two named
nested definitions, then explicitly launch the pure preview. Opening a
Workspace itself does not run the formula. Each variant is editable.

| Artificial scenario | Workspace | Expected result |
|---|---|---|
| Base | [workspace.json](workspace.json) | One truck and two vans remain for review. |
| Tighter fixed budget | [workspace-tight-fixed.json](workspace-tight-fixed.json) | Two vans only. |
| Tighter route-unit limit | [workspace-route-limit.json](workspace-route-limit.json) | One truck only. |
| Total budget too low | [workspace-abstain.json](workspace-abstain.json) | No eligible option; abstain. |
| Demand exceeds capacity | [workspace-unserved.json](workspace-unserved.json) | All fleet options infeasible; unserved labels retained. |
| Directed asymmetric cost | [workspace-asymmetric.json](workspace-asymmetric.json) | Different modeled routing costs without assuming symmetry. |

From this directory with a compatible stock CLI:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input-route-limit.json
atomloom check-workspace workspace.json
```

### Base tradeoff

| Fleet option | Per-vehicle capacity | Reserved vehicles | Fixed cost | Route units | Operating cost | Total |
|---|---:|---:|---:|---:|---:|---:|
| one-truck | 8 | 1 | 15 | 28 | 28 | 43 |
| two-vans | 4 | 2 | 7 | 42 | 42 | 49 |
| four-small | 2 | 4 | 4 | 80 | 80 | 84 |
| three-small | 2 | 3 | 3 | infeasible | — | — |
| premium-two | 4 | 2 | 16 | 42 | 84 | 100 |

The three-small option cannot cover demand eight with total reserved
capacity six. Premium-two is dominated by two-vans. Fixed budget 15,
total budget 50 and route-unit limit 45 admit one-truck and two-vans;
neither dominates the other. Fixed budget 7 leaves two-vans; route
limit 30 leaves one-truck; total budget 42 leaves neither. These are
synthetic exact arithmetic results, not measured travel distances or
real delivery/transport savings.

### Typed contract

- `customer_ids`: 1–7 distinct nonempty strings, in demand/matrix order.
  They are labels only, never addresses or actual customers.
- `demands`: one nonnegative signed-int64 quantity per customer.
- `costs`: (n+1) by (n+1) array of nonnegative int64 directed route units.
  Index 0 is the common depot, index i+1 is customer i. Symmetry and
  zero diagonal are not required.
- `scenarios`: 1–8 records with unique string `id`, nonnegative
  int64 per-vehicle `capacity`, `vehicle_count` 0..7, nonnegative
  integer `reservation_per_vehicle`, `mobilization` and
  `cost_per_route_unit`. Fixed cost is reserved count times
  per-vehicle reservation plus mobilization, even if fewer routes
  are used. Extra scenario fields are ignored.
- `fixed_budget`, `total_budget`, `max_route_units`: nonnegative
  inclusive int64 limits.

The exact native route operation visits every customer exactly once,
partitions into up to vehicle_count nonempty depot round trips with
no split delivery, and minimizes total route units subject to
per-vehicle capacity. The result's `cost` is the decimal-string
minimum route-unit count, `routes` lists customer indices (zero-based
into customer_ids, depot implied at each end), and the formula annotates
fixed cost and unserved labels. If no complete solution exists,
`routes=[]`, `cost=null` and the whole customer list is marked
unserved: **not** a computed optimal partial service plan. Equal native
route costs use deterministic permutation/cut order.

Only feasible rows enter scoring: `route_units` parsed as int64,
`operating_cost=route_units*cost_per_route_unit`,
`total_cost=fixed_cost+operating_cost`, checked exact int64 arithmetic.
Unrepresentable costs refuse the entire formula; never clip or silently
exclude an over-limit candidate. The route multiplier is uniform for
each fleet; zero is modeled as no variable cost, while still minimizing
route units. Frontiers minimize fixed_cost, operating_cost and
route_units; ties stay visible. `eligible` requires all three review
limits. The shortlist contains eligible non-dominated options or
explicit abstention, never automatic dispatch.

### Independent verification

```sh
python3 -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

The independent oracle enumerates unlabeled customer partitions,
every within-route permutation and route order, filters explicit
capacity and vehicle count constraints, and ranks exact total route
units. The checker compares both DSLs and six byte-pinned Workspaces
with deterministic ties, asymmetric and zero-valued matrices,
infeasible fleets, int64 extremes/overflow, fixed-seed tiny randomized
cases, whole malformed-input refusal and stale-pin refusal.

See the [model boundaries](../../docs/fleet-route-capacity-lab.md).
Nothing acquires a vehicle, contacts a customer, determines a real
navigation route, makes a payment or executes a delivery.
