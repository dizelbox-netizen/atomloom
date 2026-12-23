# Additional exact research statistics

These pure descriptive operations accept only saved explicit observations.
All ratios are reduced signed decimal numerator / positive denominator strings,
not floats. Integer intermediate arithmetic is widened. Errors/limits/cancellation
return no partial result. No p-values, power, forecast performance, profit,
independence, missing-data validity, or external observations are inferred.

* `metrics.weighted_moments_int(rows)`: 1–4096 closed `{value,weight}` int64
  rows, positive weights. Outputs count, total_weight decimal string, mean
  Σwx/Σw and population_variance Σw(x−mean)²/Σw. No unbiased sample correction.
* `metrics.trimmed_winsorized_mean_int(samples,trim)`: 1–4096 int64 samples,
  remove exactly trim sorted observations from each end, retaining at least one.
  Count, retained, trimmed_mean and winsorized_mean (replace removed tails with
  nearest retained endpoint, divide by original count). Ties retained by count;
  parameter is not a percentile.
* `metrics.gini_mean_difference_int(samples)`: 2–4096 int64 samples. Count,
  pairs=n(n−1)/2, mean_absolute_pair_difference = average over distinct index
  pairs i<j, including zero for tied values; original units. Not the inequality
  Gini coefficient.
* `metrics.contingency_association_int(cells,row_count,column_count)`: 2–16
  categories per axis; up to 256 unique closed integer cells
  `{row,column,count}`, zero-based indexes, nonnegative counts, unspecified
  cells zero; every marginal total must be positive. Outputs total as decimal
  string, degrees_of_freedom, exact Pearson χ²=Σ(O−E)²/E and Cramér V² =
  χ²/(total·(min(rows,columns)−1)). These are descriptive statistics only:
  small expected counts and independence assumptions are not tested.
* `metrics.rolling_ordinal_slope_int(samples,window)`: ordered int64 samples
  (2–2048); window 2–512 not greater than n. Every complete adjacent window,
  zero-based half-open start/end and exact OLS slope on ordinal x=0..window−1.
  Output unit is value per sample index, not elapsed time. No interpolation or
  incomplete window. Output is bounded by input length.
* `metrics.mean_reciprocal_rank(ranks)`: 1–4096 query outcomes, first relevant
  rank int64 1–1024 or null for no relevant item within the caller's search;
  count, hits, exact average of reciprocal ranks over all queries, null=zero.
  Does not derive relevance or evaluate beyond supplied outcomes.
* `metrics.restricted_mean_survival_int(observations,horizon)`: 1–256 rows
  in the existing `metrics.kaplan_meier_int` closed id/tick/event contract.
  Nonnegative int64 horizon no greater than max observed duration; exact
  integral of right-continuous KM estimate from 0 to horizon. At tied event
  and censor times, native KM uses the shared pre-tick risk set. A horizon of
  zero yields zero. No extrapolation, hazard model, confidence interval or
  censoring-assumption validation. Output count, horizon, restricted_mean.
