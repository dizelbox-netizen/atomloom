# Exact bounded optimization models

Pure computations under explicit mathematical objectives on caller-supplied
int64 data. Widened integer results are decimal strings, exact rational
results are reduced numerator/denominator decimal-string objects. Invalid
inputs/caps/cancellation refuse the whole output. No external allocations,
resource acquisition, future prediction or inferred model suitability.

- `optimization.simplex_projection_int(samples,target)`: 1–4096 signed
  values, target≥0. Unique Euclidean projection to x_i≥0, Σx_i=target,
  minimizing Σ(x_i−sample_i)². Output exact values in input order and
  threshold τ where x_i=max(sample_i−τ,0); threshold null when target=0
  (unique zero vector, threshold nonunique).
- `optimization.bounded_quadratic_allocation_int(rows,target)`: 1–256
  closed {desired,capacity} int64 rows, desired signed, capacity≥0;
  target 0–65536. Exact integer allocation 0≤x_i≤capacity_i, Σx_i=target,
  minimizing Σ(x_i−desired_i)² by increasing marginal costs, ties lower
  input ordinal. Output feasible, allocation and squared_error string;
  both null if infeasible. No actual transfer.
- `optimization.isotonic_regression_int(rows)`: 1–4096 closed
  {value,weight} int64 rows, weight positive. Weighted nondecreasing
  least-squares fit by pool adjacent violators, merge strictly decreasing
  adjacent means; equal fitted means may remain separate. Output
  total_sse and contiguous blocks {start,end,mean,weight,sse}, half-open
  ordinals. Not extrapolation or prediction.
- `optimization.cluster_1d_k_median_int(samples,cluster_count)`: 1–128
  signed values, 1–16 clusters ≤n; sort by value then input ordinal.
  Optimal partition into nonempty contiguous sorted clusters minimizing
  sum of absolute distances to lower median. Exact DP, equal objective
  first earlier split. Output total_cost and clusters {median,cost,ordinals}
  in sorted order. No choice of cluster count or statistical significance.
- `optimization.optimal_search_tree_int(frequencies)`: 1–128 nonnegative
  int64 frequencies for already ordered distinct keys by index. Exactly
  optimal ordered binary search tree minimizing Σfrequency·depth (root
  depth 1; successful searches only). Earliest root on equal DP cost.
  Output weighted_depth string, root ordinal, nodes in input order with
  ordinal, parent ordinal/null and depth. No unsuccessful search costs.
- `math.matrix_power_int(matrix,exponent)`: square 1–12 int64 matrix,
  exponent 0–32. Exact exponentiation by squaring, identity at zero,
  decimal-string matrix output; no floating-point or inverse powers.
