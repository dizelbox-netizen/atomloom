# Exact bounded research diagnostics and conditional tests

All operations are pure, operate on supplied observations, and return closed
receipts, reduced exact integer-string ratios, or null where undefined.
Malformed values, exceeded caps, or cancellation refuse the whole report.

* `metrics.binary_brier_decomposition_int(rows,scale)`: 1–1024 closed
  `{score:int64,actual:bool}` rows; score between 0 and positive scale.
  Groups by exactly equal score, not coarser bins. Murphy decomposition:
  reliability=Σweight(p−o)², resolution=Σweight(o−global)²,
  uncertainty=global(1−global), Brier=reliability−resolution+uncertainty.
  Output count, groups, positive_count and the four exact quantities.
  This is descriptive, not evidence of prospective calibration.
* `metrics.paired_swap_test_int(rows)`: 1–16 closed `{left,right}` int64
  pairs; nonzero right−left differences, zeros excluded. Enumerate all
  independent sign assignments of magnitudes; count absolute signed sums
  at least as large as observed (inclusive). Output nonzero, zeros, observed
  signed sum as decimal string, assignments, extreme_assignments, exact
  two_sided_p. This is conditional on the paired sign-exchangeability
  null; no evidence that observations are independent, paired correctly or
  exchangeable. All-zero input gives one assignment and p=1.
* `metrics.wilcoxon_signed_rank_exact_int(rows)`: 1–64 closed int64 pairs
  in same shape. Remove zero differences, assign doubled average ranks to
  tied absolute differences, count equal-probability sign assignments by
  subset-sum DP at least as extreme in absolute signed rank sum. Output
  nonzero, zeros, positive_rank_twice, negative_rank_twice, assignments and
  extreme_assignments as decimal strings, exact two_sided_p. This is the
  conditional sign-randomization version with tied ranks (not an
  asymptotic approximation or Pratt zero policy). No real-data proof of
  independent symmetric differences under the null; no continuity correction.
* `metrics.fisher_exact_2x2(table)`: closed `{a,b,c,d}` nonnegative
  int64 table, total 1–512. Fix row and column margins; count table weights
  C(row1,x)C(row2,col1−x). Output total, possible_tables, observed_probability,
  two_sided_p (sum of probabilities no greater than the observed table's,
  exact ties inclusive). A degenerate fixed margin can have just one table.
  No causal inference or assertion that fixed-margin validity conditions hold.
* `metrics.mantel_haenszel_odds_ratio_int(strata)`: 1–128 closed
  `{a,b,c,d}` nonnegative int64 tables, each with positive total.
  Outputs strata, weighted_cross_ad=Σad/n, weighted_cross_bc=Σbc/n,
  odds_ratio=first/second (null if denominator zero). A descriptive
  stratified common-effect estimator, no continuity correction, homogeneity
  test, confidence interval or causal interpretation.
* `metrics.rank_prefix_overlap(left,right,depth,persistence,scale)`: 1–256
  unique nonempty literal UTF-8 string keys each side, keys≤256 bytes, controls
  or U+FFFD refuse. depth≤shorter length, 0<persistence<scale≤1,000,000.
  Finite observed normalized geometric weights p^(d−1), p=persistence/scale,
  on prefix-set intersection fraction at depths 1…depth. Output depth,
  shared_at_depth, weighted_prefix_overlap; no unknown tail extrapolation
  or implicit relevance. Not infinite/extrapolated rank-biased overlap.
* `metrics.nominal_alpha_int(units,class_count)`: 1–512 closed
  `{ratings:array}` units, at most 64 ratings, classes 2–64, zero-based
  int64 class or null. Units with fewer than two nonmissing ratings are
  excluded. For each retained unit m, count directed discordant pairs and
  divide by m−1; sum and divide by total usable ratings for Do. De uses
  all usable rating marginals without replacement: unequal pairs /
  (N(N−1)). Nominal Krippendorff alpha=1−Do/De, null if no usable data
  or De=0. Output units, used_units, usable_ratings, observed_disagreement,
  expected_disagreement, alpha. No rater identity assumptions or reliability
  threshold claim; supplied units and ratings are caller-reviewed.

Statistical conditional p-values do not establish significant real-world
effects without a predeclared suitable design, assumptions and correction for
testing multiple hypotheses. No LLM, real-data, market or financial inference
is performed.
