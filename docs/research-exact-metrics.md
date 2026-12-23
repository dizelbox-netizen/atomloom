# Exact descriptive research metrics

Seven stock pure operations on explicitly supplied observations (not fetching,
training or forecasting). Ratios are always reduced decimal integer-string
objects `{"numerator":"…","denominator":"…"}`. No binary floating-point
rounding or narrowing of intermediate arithmetic. Records are closed, signed
64-bit integer fields only; 1–4096 rows/samples, except correlations need ≥2
rows. Invalid inputs or exceeded bounds refuse the whole result; cancellation
does not return a partial report. No significance, causality, calibration,
future performance or investment claim follows from these descriptive metrics.

* `metrics.quantile_loss_int(rows,quantile,scale)`: rows `{actual,prediction}`,
  0 < quantile < scale. Pinball loss is q(actual−prediction) when residual≥0,
  otherwise (1−q)(prediction−actual), q=quantile/scale. Outputs count,
  actual_below/equal/actual_above and mean_loss in input units.
* `metrics.interval_forecast_score_int(rows,alpha,scale)`: rows
  `{actual,lower,upper}`, lower≤upper, 0<alpha<scale. Closed interval coverage
  with inclusive endpoints. Winkler interval score = width plus (2/α) times
  distance outside the interval, α=alpha/scale. Outputs count, below/covered/
  above, mean_width and mean_score in input units. Caller owns nominal level.
* `metrics.pearson_r_squared_int(rows)`: rows `{x,y}`. Outputs count, defined,
  sign (−1/0/+1), r_squared (exact squared Pearson correlation). Constant
  columns: defined=false, sign and r_squared null. Not a regression or p-value.
* `metrics.spearman_rank_squared_int(rows)`: same output and row shape,
  but replace values by ordinary average ranks within ties. Twice-ranks are
  exact integers; sign and squared rho avoid approximating potentially
  irrational signed rho. Does not imply strictly monotone ordering.
* `metrics.autocovariance_int(samples,lags)`: ordered int64 array and 1–64
  distinct int64 lags in [0,n). Returns records in requested order, lag,
  pairs=n−lag, autocovariance: sum of centered products / pairs, using a single
  global sample mean. This explicit normalization is not the n-denominator
  convention, no implicit resampling or uniform-time assertion. Lag 0 is
  population variance. Units are squared input units.
* `metrics.classification_class_scores(rows,class_count)`: closed
  `{actual,predicted}` class index rows, classes 2–64, indexes 0..class_count−1.
  Returns each class ascending with support, predicted, true_positive,
  precision=TP/predicted, recall=TP/support, F1=2TP/(support+predicted).
  Zero denominator is null (not 0).
* `metrics.multiclass_brier_int(rows,class_count,scale)`: closed
  `{actual,scores}`, classes 2–64, actual valid class index, score array exact
  class count, nonnegative int64 ticks summing exactly to positive scale;
  max 65536 total score cells. Outputs count, class_count, mean_brier =
  mean of sum_j (score_j/scale−1[j=actual])² (range 0..2); no per-class
  division or normalization of invalid probabilities. This is descriptive
  multiclass quadratic loss, not a calibrated probability guarantee.
