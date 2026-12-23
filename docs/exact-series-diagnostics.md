# Exact descriptive time-series and forecast diagnostics

Pure operations over supplied exact int64 observations. Reduced rational
outputs are numerator/denominator decimal-string objects; undefined ratios
are null rather than zero. Malformed inputs, bounds and cancellation refuse
the whole result. No fetching/training, real statistical inference, temporal
leakage checks, significance, model validation or performance guarantee.

- `metrics.durbin_watson_int(samples)`: 2–4096 ordered residual values.
  Statistic Σ(e_t−e_(t−1))²/Σe_t²; count, statistic (null denominator zero).
  No critical values, p-value or regression validity claim.
- `metrics.mean_absolute_scaled_error_int(rows,training,lag)`: 1–4096
  closed {actual,prediction} int64 evaluation rows; separate training
  array 2–4096, lag 1..training size−1. Outputs count, training_pairs,
  exact MAE, naive_scale=mean training |x_t−x_(t−lag)|, MASE=MAE/naive_scale
  (null if zero). Caller must establish that training actually precedes
  evaluation and lag/missingness choices are meaningful.
- `metrics.symmetric_absolute_percentage_error_int(rows)`: 1–256 closed
  paired int64 rows {actual,prediction}. Per-row 2|actual−prediction|/
  (|actual|+|prediction|), both zero contributes 0. Output count,
  both_zero, mean_smape in [0,2] (multiply by 100 for percent).
- `metrics.rolling_median_int(samples,window)`: 1–2048 values,
  window 1–512 ≤ n. Complete adjacent windows only, zero-based half-open
  start/end and exact median, even midpoint average. No inferred time axis.
- `metrics.ljung_box_statistic_int(samples,max_lag)`: 2–2048 ordered
  values, max_lag 1–64 < n. Single global mean, r_l=Σ_{t=l}^{n−1}
  (x_t−mean)(x_(t−l)−mean)/Σ(x_t−mean)². Outputs count, max_lag,
  statistic Q=n(n+2)Σr_l²/(n−l), lags of {lag,autocorrelation}.
  All-null ratios when variance zero. No p-value, lag selection or
  regular sampling/independence assumption verification.
- `metrics.tukey_fences_int(samples,multiplier,scale)`: 1–4096 values,
  multiplier nonnegative and scale positive; use nearest-rank Q1=ceil(n/4),
  Q3=ceil(3n/4), no interpolated quartiles. Exact IQR string, lower/upper
  fences Q1−multiplier/scale·IQR and Q3+multiplier/scale·IQR, count,
  q1, q3 and zero-based below/above ordinals, strictly outside fences.
  Fence equality is not flagged. No automatic rejection or abnormality proof.
