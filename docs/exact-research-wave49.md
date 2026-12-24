# Robust regression, fixed-size contamination, cluster randomization and CUPED

Four source-drafted pure research atoms with exact integer/reduced-rational
results and closed typed inputs. Malformed requests refuse the whole result,
and operations cooperate with context cancellation.

- `metrics.siegel_repeated_median_regression_int`: 2–128 closed signed-int64
  `{x,y}` observations. For each point, exclude pairs sharing its x coordinate,
  form the exact slopes to all other points and take their median. Then take
  the median of the pointwise medians; even medians average the two central
  rationals. Return sample count, usable unordered pairs, slope and median
  residual intercept. All-x-identical data are refused. This is not the
  median of all pairwise slopes (Theil–Sen), a fit quality score, a guarantee
  against arbitrary contamination, or a confidence interval.
- `metrics.replacement_contamination_quantile_bounds_int`: 1–4096 signed
  int64 `values` within inclusive caller-supplied support bounds, an at-most
  `replacements` budget 0…sample count, positive rational quantile
  `numerator/denominator` in (0,1]. Rank ceil(nq), fixed sample size,
  sharp attainable minimum and maximum nearest-rank value under at most k
  arbitrary replacements in support, plus the observed quantile and rank.
  Extremes are attained by replacing k largest with the lower endpoint or
  k smallest with the upper endpoint. This is not delete-one sensitivity,
  trimming, a probabilistic contamination model, or a confidence interval.
- `metrics.cluster_randomization_pooled_mean_exact_int`: 2–16 closed
  `{treated:bool,values:array}` clusters, each 1–256 signed int64
  observations and total sample size ≤1024; both study arms nonempty. Enumerate
  each possible assignment of whole clusters preserving the observed treated
  cluster count; the statistic is pooled individual treated-minus-control
  mean, allowing unequal cluster sizes. Report signed observed gap, counts,
  number of assignments, number with absolute gap at least observed and
  exact conditional two-sided fraction. This fraction is a randomization
  p-value only under the stated uniform assignment of that number of
  clusters and the sharp null that permits the observed outcomes to be held
  fixed across assignments. It does not establish that randomization,
  interference assumptions or sharp null hold for actual data. It is not
  individual permutation, a cluster-average estimand, or a causal estimate.
- `metrics.cuped_covariate_adjusted_contrast_int`: 4–512 closed
  `{treated:bool,pre:int64,post:int64}` rows with at least two in each arm
  and nonconstant pooled pre-period covariate. Exact pooled slope
  θ=Σ(x−x̄)(y−ȳ)/Σ(x−x̄)², adjusted outcomes y−θ(x−x̄), and raw versus
  adjusted treated-minus-control mean gaps, plus both arms' raw/adjusted
  means and sample variances (ddof=1). The choice of pre-period covariate,
  absence of treatment leakage, assignment, independence, estimate bias
  and generalizability require separate study-design checks. No p-value,
  standard error, guaranteed variance reduction, or causal claim.

See the [editable example and oracle](../examples/exact-research-wave49/README.md).
