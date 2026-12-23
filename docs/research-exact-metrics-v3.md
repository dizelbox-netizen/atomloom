# Exact comparison and agreement diagnostics

All operations are pure; input rows are closed and exact (int64 unless noted),
output ratios are reduced decimal integer-string numerator/denominator objects.
No input data is obtained by the operation. Invalid input, bounds or cancel
refuse the whole output. No inferential significance, model improvement,
investment or performance guarantee, sample independence, or calibration proof.

* `metrics.binary_average_precision_int(rows)`: 1–1024 `{score:int64,actual:bool}`
  rows. One threshold per distinct score descending, ties included together.
  Count positives/negatives and noninterpolated average precision Σ(Δrecall ·
  precision) with no trapezoidal interpolation; null if no positives.
* `metrics.ensemble_crps_int(rows)`: 1–1024 closed `{actual,ensemble}` rows,
  ensemble 1–256 int64 members, total≤65536 members. Treat equally weighted
  supplied members as empirical predictive distribution. CRPS =
  mean_i |member_i−actual| − Σ_{i<j}|member_i−member_j|/m² per row.
  Output count, ensemble_members total, mean_crps (original units). No
  finite-ensemble correction or inferred ensemble weights.
* `metrics.energy_distance_squared_int(left,right)`: each array 1–2048 int64
  elements. Empirical two-sample energy statistic 2E|X−Y|−E|X−X'|−E|Y−Y'|;
  each expectation uses all ordered index pairs with replacement, including
  diagonals. Output left_count, right_count, energy_distance_squared (original
  units, i.e. square of distance under the square-root convention).
  No unbiased U-statistic, distribution-test p-value or equality guarantee.
* `metrics.hodges_lehmann_shift_int(left,right)`: each array 1–256 int64
  elements; product≤16384. Median of all right−left cross-index differences
  (even midpoint exact). Output left_count, right_count, pairs, median_shift.
  This is the two-sample shift estimator; no paired signed-rank variant,
  confidence interval or location-shift assumption validation.
* `metrics.concordance_correlation_int(rows)`: 2–4096 paired `{x,y}` rows.
  Lin concordance = 2Cov_population/(Var_population(X)+Var_population(Y)+
  (mean(X)−mean(Y))²), null for denominator zero. Count and
  concordance_correlation; constant unequal pairs can validly yield zero.
* `metrics.squared_error_skill_int(rows)`: 1–4096 paired
  `{actual,prediction,baseline}` rows. Output count, model_mse, baseline_mse
  (squared input units), skill=1−model_mse/baseline_mse (null if baseline MSE
  zero). May be negative without lower bound. Caller owns baseline comparability.
* `metrics.cohen_kappa_int(rows,class_count)`: 1–4096 `{left,right}` pairs,
  class_count 2–64, zero-based indexes. Unweighted chance-corrected agreement,
  count, agreements, observed_agreement, expected_agreement from empirical
  marginals, kappa=(observed−expected)/(1−expected), null if expected=1.
  No independence, rater competence or class ordering assumption.
