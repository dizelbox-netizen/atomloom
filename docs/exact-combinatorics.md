# Exact combinatorial enumeration and interval optimization

Pure operations on explicit data, signed int64 inputs and widened integer
results as decimal strings. Malformed values, bounds and cancellation refuse
the entire result. No external actions or inference.

- `math.subset_sum_count_int(samples,target)`: 0–256 nonnegative int64
  samples, target 0–4096. Counts all index-distinct subsets summing exactly
  to target, including empty; zeros double the count where appropriate.
  Decimal string count, not a witness or enumeration of selected values.
- `math.bounded_composition_count_int(capacities,target)`: 0–128
  nonnegative int64 capacities; target 0–4096. Number of ordered integer
  vectors 0≤x_i≤capacity_i and Σx_i=target. Empty vector contributes one
  only for target zero. Sliding-window exact DP, decimal string result.
- `math.combination_rank_int(population,selected)`: population 0–256,
  strictly increasing zero-based selected indexes within population.
  Lexicographic rank starting zero among all same-length combinations.
  Output choose, rank and total as decimal strings for rank and total,
  choose int64. Empty selection allowed.
- `math.combination_unrank_int(population,choose,rank)`: population 0–256,
  choose 0..population, canonical unsigned decimal rank string ≤80 bytes,
  less than binomial(population,choose). Inverse lexicographic mapping to
  ascending array of selected indexes. No implicit population values.
- `optimization.minimum_interval_stabbing_int(rows)`: 0–4096 closed
  {start,end} signed int64, start<end, half-open integer intervals.
  Minimum number of integer points hitting all intervals, greedy in
  ascending (end,start,ordinal), selecting rightmost admissible end−1.
  Output count and sorted points. Empty inputs yield empty witness.
- `optimization.minimum_cost_interval_cover_int(rows,start,end)`: target
  signed half-open [start,end), nonempty; 0–512 closed {start,end,cost}
  candidates, start<end, int64 nonnegative costs. Clip intervals to target,
  discard disjoint after validation; choose subset covering full target
  minimizing sum of costs. Exact acyclic endpoint DP; ties keep first
  relaxation (ascending reached endpoint, original input order). Output
  feasible, total_cost decimal string or null, selected_ordinals in
  coverage advancement order. No partial cover on impossible.
