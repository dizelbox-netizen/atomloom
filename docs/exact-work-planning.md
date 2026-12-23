# Exact work planning

These pure operations act only on caller-supplied fictional data. They do not change queues, machine allocations, caches or files. All job, resource, permutation, and merge positions are zero-based ordinals; input tables are closed.

| Atom | Typed ports | Result |
|---|---|---|
| `optimization.minimum_weighted_tardiness_int@1.0.0` | `jobs: records` with positive int64 `duration`, nonnegative int64 `due` and `weight` (≤14) | Object with exact decimal total and ordinal job order. One continuous job at a time from tick zero, all jobs available initially, no preemption. Minimizes sum of weight × max(0, completion−due); equal optima choose lexicographically first order. |
| `optimization.preemptive_deadline_feasibility_int@1.0.0` | `jobs: records` with int64 `release < deadline`, positive int64 `duration` (≤128) | One ideal preemptible machine at unit speed with no overhead. Earliest deadline among released jobs, ties by original ordinal. Half-open segments end at or before each deadline and merge adjacent pieces of the same job. A provably infeasible case reports false and null segments, not a partial schedule. |
| `optimization.permutation_minimum_swaps_int@1.0.0` | `order: array`, permutation of int64 `0..n−1` (≤1024) | A minimum-size swap witness sorting the permutation to identity; fix each lowest incorrect position in order by swapping with the current position of its desired value. |
| `metrics.reference_reuse_distance_int@1.0.0` | `references: array` of int64 tokens (≤2048) | One `{ordinal,distance}` row per access; distance counts distinct tokens strictly since the same token’s previous access. Cold/null differs from immediately reused/zero. No identities echoed and no cache policy simulated. |
| `optimization.capped_integer_max_min_shares_int@1.0.0` | `demands: array` of nonnegative int64 caps (≤512), `budget: int64` nonnegative | Indivisible unit water filling: largest affordable common floor, capped per demand, then at most one remainder unit per unfinished demand in input order. Emits `{ordinal,allocated}` rows. No allocation side effects, weights or divisibility assumptions. |
| `optimization.minimum_adjacent_merge_cost_int@1.0.0` | `weights: array` of positive int64 run sizes (≤64) | Exact decimal minimum cumulative merge I/O in the one-pass cost model (sum weights of each merge). Adjacent runs only; lowest split on each tied span, recursive left-before-right postorder `{start,split,end}` witnesses with half-open ranges. Not Huffman (which permits reordering) or an optimal search tree (keys are not removed at internal nodes). |

Empty inputs give empty witnesses and zero costs where applicable. Invalid values or bounds refuse; no partial results.
