# Exact finite time-series and dynamical diagnostics

Eleven pure operations on caller-supplied integer sequences. Time is
implicit equally spaced sample ordinal unless otherwise stated; no
timestamp interpolation, fitting on a hidden holdout, forecasts, market
profit, significance tests or stationarity inference. Exact reduced
rational strings use numerator/denominator (integer has no slash).
Signed differences widen before multiplication. Bounded inputs,
cancellation during parsing/outer work loops and before 1 MiB whole
output cap; no partial output. Offline smoothers/decompositions use
future observations within the supplied sequence and must not be treated
as causal real-time filters.

* `metrics.banded_dynamic_time_warp_int(left,right,radius)` and
  `metrics.banded_discrete_frechet_int(left,right,radius)`: each sequence
  has 1–128 samples, radius integer 0–128. Paths start (0,0), end
  (n−1,m−1), monotone steps (1,1),(1,0),(0,1); every cell satisfies
  |i−j|≤radius. Unreachable endpoints refuse. DTW minimizes **sum**
  of squared point differences; discrete Fréchet minimizes **maximum**
  squared difference along path. No division by path length, no square
  root. At each cell compare full combined cost; equal costs prefer
  diagonal predecessor, then previous left-sequence ordinal, then
  previous right-sequence ordinal (not lexicographically smallest
  entire path). Output cost_squared and exact ordered path.
* `metrics.recurrence_quantification_int(samples,tolerance,theiler,minimum_run)`:
  2–256 scalar samples; recurrence iff |x_i−x_j|≤tolerance≥0.
  Exclude ordered cells |i−j|≤theiler (0…n−2), including main diagonal;
  report eligible count, recurrence count, recurrence rate.
  Maximal diagonal (i+1,j+1) and vertical (i+1,j) consecutive recurrent
  runs of length≥minimum_run (2…n) contribute all their cells once
  per direction. Determinism = diagonal cells/recurrences; laminarity =
  vertical cells/recurrences; null when no recurrence. Excluded cells
  interrupt runs. No embedding, recurrence significance or chaos claim.
* `metrics.overlapping_variance_ratio_profile_int(increments,lags)`:
  3–512 supplied increments, unique 1–32 lags k with 2≤k<n.
  Common drift m=mean(increments), denominator k×mean((x−m)²).
  Numerator mean across n−k+1 overlapping k-sums of (sum−km)².
  Returns supplied lag order, windows and ratio. Constant increments
  refuse. Descriptive population-moment ratio, not finite-sample
  bias-corrected Lo–MacKinlay test; no random-walk determination.
* `metrics.classical_additive_seasonal_decomposition_int(samples,period)`:
  6–512 samples, period 2–64, at least three complete cycles and
  length divisible by period; no missing values. Odd p centered
  p-point average; even p centered average of two adjacent p-point
  averages (endpoint half weights). Mean detrended value by original
  ordinal modulo p, then subtract mean of phase means (sum zero).
  Output trend, repeated seasonal component, remainder per ordinal.
  Trend/remainder absent (null) at uncenterable edge positions.
  Entire-series retrospective decomposition, no extrapolation.
* `metrics.optimal_piecewise_constant_sse_int(samples,segments,minimum_size)`:
  1–128 samples, exact segment count 1–16, positive minimum length,
  feasible total length required. Global finite DP minimizes sum
  of within-segment squared deviations about segment means. Ties
  choose lexicographically smallest sequence of end boundaries.
  Outputs half-open ordinal ranges, means, SSE and total SSE.
  Segment count/minimum size caller chosen, no inferred change-point
  significance or complexity penalty.
* `metrics.conditional_autoregression_ols_int(samples,order)`:
  4–256 samples, order p=1…8, n≥2p+2. Fit x_t = intercept +
  Σ a_j x_{t−j} by exact ordinary least squares conditional on initial
  p observations. Refuse rank-deficient normal equations. Return
  intercept then coefficients in lag1…lagp order, residual SSE,
  regression observation count n−p. No stationary model assumption,
  coefficient significance, predictive validity or forecast.
* `math.audit_ar_strict_schur_stability_int(coefficients,denominator)`:
  1–8 signed coefficient numerators, common positive denominator,
  AR convention characteristic polynomial P(z)=z^p−a1 z^(p−1)−…−ap.
  Discrete-time strict stability iff all characteristic roots lie
  inside unit disk; equivalent reciprocal lag-polynomial outside
  criterion. Exact real Schur reduction on integer coefficients:
  if |trailing|≥|leading|, fail at current degree (unit-circle
  boundary not stable); otherwise next vector = leading×original
  minus trailing×reversed, drop cancelled constant and divide
  common gcd. Outputs strictly_stable and first failing degree or
  null. This is algebraic stability of supplied coefficients only.
* `metrics.scalar_kalman_rts_smoothing_int(samples,transition,process_variance,observation_variance,initial_mean,initial_variance)`:
  1–32 samples, rational parameters as closed {numerator,denominator}
  positive denominators. Scalar model x_t=a x_{t−1}+w_t, y_t=x_t+v_t
  with independent zero-mean noises Q≥0, R>0, prior mean at first
  observation integer and prior variance P0>0. Reject a=0,Q=0 and
  nonpositive prediction covariance. Filter all observations with
  exact scalar gain, then backward Rauch–Tung–Striebel gain using
  successive predicted variances. Output each prior, filtered and
  smoothed mean/variance; smoother uses future observations. Model
  covariance and Gaussian interpretation assumptions supplied, not
  estimated or verified. No missing observations or actual forecasts.
* `metrics.hodrick_prescott_decomposition_int(samples,lambda)`:
  3–32 samples, rational λ≥0; exact trend minimizes
  Σ(y−trend)² + λ Σ second_difference(trend)² (natural finite ends).
  Solve (I+λDᵀD) trend=y exactly; λ=0 returns original values and zero
  cycle. Outputs trend/cycle per ordinal; retrospective two-sided
  smoothing, no optimal λ or cycle interpretation claim.
* `metrics.detrended_fluctuation_squared_profile_int(samples,scales)`:
  6–512 samples, 1–32 distinct scales 3≤k≤floor(n/2).
  Integrate globally centered series; partition into forward disjoint
  length-k blocks from ordinal 0, discard trailing incomplete block.
  Fit a line (intercept + ordinal) to integrated values within each
  block; report mean squared detrended residual over covered points
  (DFA fluctuation squared), block count and coverage. No log-log
  regression, exponent, Hurst estimate or long-range dependence test.

[Editable eleven-operation laboratory](../examples/timeseries-wave68/).
