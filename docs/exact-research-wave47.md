# Survey design, censoring, nonadditivity, and Markov occupation evidence

Four bounded, deterministic pure stock operations. All rational results are
reduced `{"numerator":"…","denominator":"…"}` with positive denominator.
No provider calls, fitting of sampling probabilities, stochastic simulation,
p-values, or unsupported inferential conclusions.

* `metrics.horvitz_thompson_total_variance_int`: ordered sampled integer
  `values` (1–16), square `joint_weights`, integer `scale` 1–1,000,000.
  Each diagonal represents first-order inclusion probability πᵢ; each matrix
  entry represents second-order probability πᵢⱼ, both divided by scale.
  All entries are strictly positive, symmetric and satisfy the pairwise
  Fréchet bounds. Returns sample count, estimated finite-population total
  Σyᵢ/πᵢ, estimated design variance
  ΣᵢΣⱼ (πᵢⱼ−πᵢπⱼ)/πᵢⱼ × (yᵢ/πᵢ)(yⱼ/πⱼ), and variance_nonnegative.
  A variance estimate may be negative and is preserved. Pairwise bounds are
  necessary but not sufficient for a globally feasible sampling design.
  Valid design probabilities, full population coverage, nonzero second-order
  probabilities for relevant pairs, and the actual sample design remain
  caller assumptions. No confidence intervals.
* `metrics.gehan_wilcoxon_statistic_int`: `left`, `right` each 1–512
  closed `{time: nonnegative int64, event: bool}` records (event false
  means right censored at the observed time). An earlier observed event
  strictly before the other record's time establishes a comparable pair.
  Equal times, including event/censor ties, contribute zero and are counted
  separately; differing times with earlier censor are unresolved. Returns
  both group counts and pair categories, comparable pairs and signed score
  (positive means more earlier-left events than earlier-right). This is
  the strict-time Gehan pairwise score, not a censoring-adjusted probability,
  variance-standardized test, or equivalence claim.
* `metrics.tukey_one_degree_nonadditivity_int`: rectangular balanced
  `table`, 3–32 rows and columns of signed int64. Fits the standard
  additive row/column mean decomposition, then projects its residual onto
  the product of centered row and column effects. Returns row/column counts,
  additive residual sum of squares, one-degree nonadditivity sum of squares,
  remaining sum of squares and df, and the exact variance-ratio F statistic
  (null if remaining SS is zero). Refuses zero product-regressor norm or
  malformed input. Does not test arbitrary interactions, normality, or
  independence; no p-value or model acceptance.
* `probability.markov_occupation_count_pmf_int`: 1–8 nonnegative integer
  `initial_weights` and square nonnegative `transition_weights`, each
  weight ≤1,000,000, initial and each row total positive; normalize separately.
  `target_state` zero-based index, `steps` 0–24 transitions. Exact dynamic
  programming propagates state and count together, returning the complete
  distribution over 0…steps+1, including zero-probability bins, and expected
  number of visits over positions X₀,…,X_steps. Initial occupancy is included,
  even at zero steps. Assumes supplied homogeneous Markov transition model;
  no prediction calibration or inferred transition probabilities.

Every handler checks context cancellation, closed input contracts and caps;
errors refuse the whole result. The example in
[examples/exact-research-wave47](../examples/exact-research-wave47/)
includes independent Python arithmetic, strict pair enumeration, orthogonal
sum-of-squares contrast calculations and exact Markov path enumeration.
