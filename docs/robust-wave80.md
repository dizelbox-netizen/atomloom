# Finite robust estimation and uncertainty bounds

Eleven pure exact diagnostics on supplied finite samples, interval
completions and fitted candidate models. No population identification
without stated assumptions, sampling uncertainty estimate, robust
generalization guarantee, outlier deletion recommendation, statistical
significance, forecast, or actual action. Inputs signed int64; exact
integer/rational differences, products and ratios, reduced rational
strings (integers omit slash). Bounded work, cancellation in parsing,
outer loops and before 1 MiB whole output cap; no partial results.

## Sharp uncertainty bounds under independent intervals

* `metrics.sharp_interval_sample_variance_bounds_int(intervals)`:
  2–16 closed {lower,upper} ordered int64 endpoints, unknown real
  observation independently in each **closed continuous** interval.
  Sample variance denominator n−1. Global minimum by minimizing
  Σ distance(m,[lower_i,upper_i])² over scalar m; clamp observations
  to optimizing m. Evaluate all endpoints and stationary means of
  the active endpoints on each consecutive breakpoint interval
  (flat minimum uses first endpoint). Maximum of convex variance
  occurs at a box vertex; exhaust all endpoint masks.
  Return exact extrema and actual witnesses (minimum rational strings,
  maximum integer ticks), smallest optimizing m and first ascending
  endpoint mask on ties. No correlated interval constraints or
  epistemic probability weights; bounds are sharp only under product box.
* `metrics.sharp_interval_sample_covariance_bounds_int(pairs)`:
  2–8 closed {x_lower,x_upper,y_lower,y_upper} records, ordered
  continuous intervals independently for every coordinate of every
  pair. Sample covariance denominator n−1; bilinear/multiaffine
  in x,y so extrema occur at vertices. Enumerate all 2^(2n)
  endpoint masks; exact minima/maxima and witnesses. Ties first
  ascending mask (x bit 2i, y bit 2i+1; lower endpoint 0).
  No monotonicity/co-dependence constraints; not correlation bounds.
* `metrics.finite_interval_kendall_tau_a_bounds_int(pairs)`:
  same pair schema but **integer** completions only; each coordinate
  ranges through every integer in its inclusive interval. Cartesian
  completion count cap 65,536, whole refusal above cap. Tau-a =
  (concordant pairs−discordant pairs)/C(n,2), ties in either coordinate
  count zero. Exact min/max and first lexicographic row-major x,y
  witnesses, completion count. No tau-b correction, no population
  rank association claim. Can differ from continuous-interval model.

## Resistant location, scale and covariance

* `metrics.explicit_group_median_of_means_int(groups)`: 1–64 caller
  supplied nonempty groups, ≤256 values each and ≤2048 total.
  Equal-weight group means (not size-weighted); median midpoint of
  two central group means when even. Group means in original order.
  No random grouping, independence assumption or confidence bound.
* `metrics.unscaled_robust_pair_distance_scales_int(samples)`:
  2–256 signed int64 values, duplicate observations allowed.
  Pair distances |xi−xj| for i<j. Qn raw = k-th sorted pair distance,
  h=floor(n/2)+1, k=C(h,2) one-based. Sn raw =
  lower median across i of upper median across all j of |xi−xj|
  (self included). Shamos raw = ordinary median of distinct-ordinal
  pair distances with midpoint for even count. Report pair count
  and Qn index. No asymptotic normal-consistency constants, finite
  sample bias corrections or robust standardized residual cutoff.
* `metrics.minimum_covariance_determinant_subset_int(points,keep)`:
  2–12 rectangular points, dimension 1–4; keep h≥dimension+1≤n.
  Exhaust all h-point ordinal subsets. Exact sample covariance
  denominator h−1 and determinant; choose minimum determinant,
  lexicographically first subset on tie. Return mean, covariance,
  determinant and singular flag. Singular subsets permitted and
  can win (zero determinant); no inverse, ridge, reweighting or
  asymptotic MCD correction. This is finite raw subset objective, not
  a robust estimator validity guarantee.

## Robust affine line diagnostics

Closed paired records {x,y}; intercept + slope*x model. Lines fitted
without rounding; no extrapolation, significance, rank confidence,
probability or robustness guarantees. Repeated x values allowed unless
all identical for observed-pair methods. For all observed-pair searches
iterate original pair ordinals i<j lexicographically and skip equal x.

* `metrics.least_trimmed_squares_line_int(pairs,keep)`:
  2–12 paired rows, 2≤h≤n. Exhaust every h-row subset, exact ordinary
  least-squares line on subset; choose smallest subset SSE, first
  lexicographic subset on tie. Rank-deficient subset (all x equal)
  uses canonical constant representative slope 0, intercept subset
  mean y, flag subset_slope_identifiable=false. This realizes global
  finite trimmed SSE objective, not a unique line or calibrated
  regression; slopes on rank-deficient subsets not identified.
* `metrics.affine_quantile_regression_exact_int(pairs,tau_numerator,tau_denominator)`:
  2–128 rows with at least two distinct x, rational 0<tau<1.
  Minimize sum pinball losses tau*r if residual r=y−fit≥0,
  (tau−1)r otherwise. Full-rank two-parameter design ensures
  coercivity of this finite convex piecewise-linear loss;
  some optimum is an arrangement vertex where two residuals
  vanish at distinct x. Exhaust those lines, tie first seed pair.
  Return representative intercept/slope, objective and seed pair;
  no unique optimum or quantile-coverage claim.
* `metrics.minimax_absolute_residual_line_int(pairs)`: 2–128 rows,
  at least two distinct x. Minimize maximum absolute residual.
  For fixed slope b choose intercept midpoint of min/max(y−bx),
  radius half range. Convex piecewise-linear radius in slope,
  coercive when x varies; some optimum at pair-slope breakpoint.
  Exhaust pair slopes, tie first seed pair, midpoint intercept.
  Exact finite minimax representative, not interval confidence.
* `metrics.observed_pair_consensus_line_int(pairs,tolerance)`:
  2–128 rows, ≥2 distinct x, nonnegative residual tolerance ticks
  inclusive. Exhaust only lines through two observed points of
  distinct x; maximize inlier count, then minimize sum absolute
  residual within inliers, then first seed pair. Report line,
  original inlier ordinals/count and residual sum. Deterministic
  pair-hypothesis search, not global optimality over arbitrary
  lines (an optimal tolerance strip need not touch seed points).

## Deletion sensitivity

* `metrics.delete_k_sample_variance_envelope_int(samples,delete_count)`:
  2–16 signed int64 values, delete_count 0…n−2. Exhaust every subset
  of n−delete_count retained original ordinals, exact sample
  variance denominator retained_count−1. Report extrema, first
  lexicographic kept-ordinal witnesses and subset count. Finite
  deletion envelope, not an instruction to discard observations,
  replacement-contamination bound or statistical uncertainty estimate.

[Editable eleven-operation robust research lab](../examples/robust-wave80/).
