# Analyze an imported dependency graph

The pure `graph.ready_batches@1.0.0`,
`graph.critical_path_int@1.0.0` and `graph.reachable@1.0.0` atoms
accept `nodes: records` of `{id,duration}` and `edges: records`
of `{from,to}`. A directed edge goes from prerequisite to dependent.
Durations are nonnegative int64 values in one user-defined unit.
Unknown endpoints, duplicate node IDs or edges, self-edges and
cycles are rejected, even in a disconnected component.

Ready batches are numbered from 1 with node IDs sorted in bytewise
order; a batch contains nodes whose predecessors are all in earlier
batches. The critical path reports the largest summed node duration
and its route, not a staffing schedule. Equal predecessor durations
choose the lexically smaller predecessor; equal finishing durations
choose the lexically smaller sink. An unrepresentable total is invalid.
Reachability takes a known `start` ID and returns its strict descendants
in bytewise order. These are local analyses, not task dispatch or network
traversal.

For one-to-one eligibility rather than prerequisite order, use
[the local maintenance-slot formula](../examples/maintenance-slot-assignment/flow.loom).
Its `graph.bipartite_match@1.0.0` maximizes the number of pairs from two
separate ID lists and explicit allowed links. It reports unmatched IDs
and does not weight, book, or dispatch an assignment.
[The recurring formula](../examples/recurring-maintenance-assignment/flow.loom)
expands dates and validates all submitted eligibility before removing holidays.

When candidate links also have nonnegative integer costs, the
[weighted formula](../examples/maintenance-cost-assignment/flow.loom)
first retains the maximum number of possible assignments, then minimizes
their total cost. It does not drop a possible assignment to obtain a
smaller total. Both unmatched lists remain explicit.

```sh
go run ./examples imported-workbench-plan
```

The synthetic fixture decodes separate CSV inputs with exact schemas,
compares observed schema against older rows, and reports ready batches,
a 14-unit critical path, and downstream nodes. The offline release gate
also tests the same formula with an unknown dependency and a cycle.

The opt-in socket-free reviewer in `examples/workbench-planning-app`
packages the exact same imported formula bytes rather than copying
its rules. It checks that both application routes and the direct
formula have the same plan hash, then verifies locked replay of the
critical path and schema drift. Nothing is dispatched or published.

### Explain cycles without calculating a schedule

`graph.strong_components` examines the same exact typed node and edge
records as the dependency graph operations. Each component returns sorted
`nodes`, a `cyclic` flag and a `self_loop` flag. A multi-node group is
mutually reachable; a singleton is cyclic only if it has a direct self-loop.
Groups sort by their first member. The function permits cycles to report
them, but rejects duplicate or missing identifiers, duplicate edges and
unknown endpoints. It does not infer priorities, schedule or dispatch jobs.

The [cycle audit portable formula](../examples/dependency-cycle-audit/flow.loom.json) contrasts a
failed DAG schedule calculation with the exact reported two-node cycle,
self-loop and acyclic singleton on the same synthetic graph.

`graph.cycle_impact` uses the same graph rules. It separates actual cycle
members from noncyclic descendants blocked by a cycle, by following
edges from prerequisites to dependents. Remaining nodes are reported as
`unblocked` by cycles, not necessarily ready to run. A prerequisite pointing
into a cycle is not downstream of that cycle. Each vertex appears once,
with results sorted by exact ID.

### Exact behavior evidence

The optional source-only `catalog-behavior/graph.json` ledger is part of
the default offline test gate. It lists exact registered graph operations
with concise behavior and bounds notes, and independent typed success
and semantic rejection fixtures. The runner checks the full native
`graph.` roster against the real registry, executes each case and compares
the entire normalized result or expected error code. Its coverage applies
to the graph family only. The ledger is not runtime metadata and does not
affect catalog size, plan hashes or package pins.

## Audit critical slack and implied edges

`graph.critical_slack_int@1.0.0` reports every node's earliest and latest
feasible start and finish, and its slack against the common earliest project
finish. Zero-slack nodes include ties across critical branches; this differs
from returning one deterministic critical path.

`graph.transitive_redundancies@1.0.0` reports only declared edges for which
another directed path already relates the endpoints. It ignores durations,
keeps the input unchanged, and never removes or schedules dependencies.
Both accept the same acyclic graph and return rows in stable identifier
order. The [synthetic audit](../examples/dependency-slack/flow.loom.json)
finds slack 4 on node C and the redundant link A → D.
