# Exact bounded optimization and graph computations

These are pure computations on caller-supplied integer data. No network,
resource acquisition, scheduling actions, or financial inference. Closed records,
explicit signed int64 values, exact widened arithmetic, complete optimal
solutions within the specified finite profile; cancellation/refusal never
returns a partial result. All indexes are zero-based input ordinals.

- `optimization.weighted_interval_schedule_int(rows)`: 0–4096
  `{start,end,value}` signed integer rows, start<end, half-open intervals
  (touch allowed). Weighted interval scheduling DP maximizes sum of selected
  values; empty selection permitted. Sort by (end,start,input ordinal); on
  equal DP objective prefer excluding current interval. Output exact
  total_value decimal string and selected_ordinals in sorted order.
- `optimization.minimum_set_cover_int(rows,universe_count)`: universe
  size 1–64, 0–18 closed rows `{cost,members}`, nonnegative int64 cost,
  nonempty unique valid index members. Exact subset enumeration with safe
  pruning, minimum total cost then fewer subsets then lexicographically
  earlier selected input ordinals. Output feasible, total_cost decimal/null,
  selected_ordinals (ascending, empty on impossible).
- `graph.shortest_weighted_path_int(edges,node_count,source,target)`:
  directed graph 1–512 numbered nodes, 0–4096 closed `{from,to,cost}`
  nonnegative costs; self edges refused, parallel edges permitted. Dijkstra
  chooses lowest numbered unsettled node on equal distance and preserves
  first discovered predecessor in input edge order on equal relaxation.
  Source=target valid (zero cost). Output reachable, distance exact decimal
  or null, nodes and edge_ordinals along path (empty if unreachable).
- `graph.maximum_flow_int(edges,node_count,source,target)`: directed graph
  2–128 numbered nodes, 0–512 closed `{from,to,capacity}` edges, nonnegative
  int64 capacities, distinct endpoints and source!=target. Parallel and
  opposite directed arcs kept separate. Exact Dinic augmentations in input
  order. Outputs maximum_flow and cut_capacity exact decimal strings,
  source_side residual-reachable nodes ascending (minimum cut witness),
  edge_flows in input order (edge_ordinal and int64 flow). No actual transfer.
- `graph.minimum_spanning_forest_int(edges,node_count)`: undirected graph
  1–512 numbered nodes, 0–4096 closed `{from,to,weight}` signed costs,
  no self edges, parallel edges permitted. Kruskal by (weight,input ordinal);
  returns number of components including isolated nodes, total_weight exact
  decimal string and selected edge_ordinals in selection order.
- `sequence.longest_common_subsequence_int(left,right)`: arrays 0–512
  int64 elements each; exact LCS DP with duplicate values treated as distinct
  positions. Match equal current elements; otherwise skip left on equal
  residual optimum. Output length and ordered matches
  (left_ordinal,right_ordinal); no fuzzy equality or value echo.
- `optimization.segment_least_squares_int(samples,segment_count)`: 1–128
  ordered int64 samples, 1–16 segments ≤ sample count. Partition into exactly
  that many nonempty adjacent segments, piecewise-constant fitted mean and
  sum of squared residuals. Exact rational DP minimizes total SSE, choosing
  first earlier split encountered on equal cost. Outputs total_sse and
  segments (half-open start/end, mean, sse) with reduced rational numerator/
  denominator decimal strings. No choice of segment count, changepoint
  significance, time interpolation or out-of-sample prediction.
