# Finite retrospective finance laboratory

Eleven pure operations for supplied, historical or hypothetical accounting
records and finite scenarios. No broker, market data, external action,
order submission, investment recommendation, return forecast, annualized
projection, trading-profit target or guarantee. They are mathematical
models and diagnostics, not a way to validate a strategy without
independent holdout, costs, execution feasibility and relevant assumptions.
All input numbers are signed int64 with explicit domains; same currency,
units and time frequency are caller responsibilities. Arithmetic widens
before differences/products; exact rational strings reduced, integers
without slash. Bounded parsing, cancellation in outer loops and before
1 MiB whole-result cap; no partial outputs.

## Performance and attribution

* `finance.boundary_time_weighted_return_int(periods)`: 1–256 closed
  {begin,end,flow} rows, begin>0, end≥0, end−flow≥0; signed external flow
  positive deposit, negative withdrawal, assumed at period **end**,
  end valuation after flow, before next period. Require next begin=prior
  end exactly. Gross factor (end−flow)/begin; returns factor−1,
  chain product−1. Reports period return and chained factor per ordinal.
  Flow inside period not supported; no time or valuation interpolation.
  A zero factor represents complete loss in this arithmetic chain and
  subsequent recapitalization does not reverse it in the chained result.
* `finance.modified_dietz_return_int(initial,final,horizon,flows)`:
  initial>0, final≥0, horizon T>0; 0–256 closed {tick,amount} rows,
  0≤tick≤T, signed external deposit/withdrawal as above. Exact algebra
  for the Modified Dietz approximation: gain = final−initial−Σamount;
  weighted capital = initial+Σ amount×(T−tick)/T, strictly positive
  required. Return gain/weighted capital. Includes gain and denominator;
  no valuation at each flow, hence not equivalent to exact TWR in
  general. Multiple flows at the same tick allowed.
* `finance.brinson_fachler_attribution_int(rows,scale)`: 1–256 group
  records {portfolio_weight,benchmark_weight,portfolio_return,
  benchmark_return}. Positive shared scale, nonnegative weights each
  portfolio vector sums exactly to scale. Return integer ticks/scale
  (signed). Rb=Σ wb rb, Rp=Σ wp rp. Per group allocation
  (wp−wb)(rb−Rb), selection wb(rp−rb), interaction (wp−wb)(rp−rb).
  Totals plus group rows, exactly sum to Rp−Rb. One-period arithmetic
  attribution of supplied complete groups, no linked multiperiod
  attribution or economic causal meaning.

## Risk and model diagnostics

* `finance.portfolio_variance_contributions_int(returns,weights,scale)`:
  2–256 observation rows, 1–16 assets. Signed weights numerator/positive
  scale, sum exactly scale (net invested, short positions possible);
  returns in common ticks (not divided by scale). Sample covariance with
  n−1 denominator; portfolio return wᵀr. Euler variance contribution
  w_i Cov(r_i,r_portfolio) (may be negative), sum is portfolio sample
  variance. Variance share contribution/variance; null for zero variance.
  Returns portfolio and asset mean, covariance, contribution and share;
  squared risk units, no volatility square root or annualization.
* `finance.scenario_shortfall_contributions_int(losses,weights,tail_numerator,tail_denominator)`:
  1–256 scenarios, 1–16 component loss ticks per scenario (positive
  adverse loss, negative gain); positive relative scenario weights,
  tail probability fraction 0<tail≤1 (not confidence level). Total loss
  is sum of components. Select upper loss tail with exact fractional
  mass, ties at boundary share common inclusion fraction. Report boundary
  total loss, inclusion fraction of boundary group, weighted average
  total tail loss and component contributions using same included mass.
  Components exactly sum to total. Caller-supplied scenario probability
  weights, no distribution estimation, future VaR/ES or validation.
* `finance.active_tracking_risk_int(portfolio,benchmark)`: 2–1024 aligned
  return ticks each. Active series = portfolio−benchmark, sample mean
  and tracking error squared = sample variance (n−1 denominator).
  Information ratio squared = mean²/variance with separate mean sign;
  both null when variance zero. Same-period samples only, no annualization.
* `finance.target_partial_moments_int(samples,target)`: 1–1024 return
  ticks and signed target. Lower/upper first and second partial moments
  average max(target−x,0) and max(x−target,0) and squares over all rows,
  including equality. Below/equal/above counts; Omega = upper first /
  lower first (null if lower zero). Descriptive threshold score,
  no normality or future-return model.

## Cashflows and historical execution arithmetic

* `finance.periodic_cashflow_duration_convexity_int(cashflows,yield_numerator,yield_denominator)`:
  1–128 closed {tick,amount} positive/nonnegative cashflows, tick
  0–128 equal periods (duplicate periods summed by arithmetic),
  at least one positive amount; rational periodic yield y>−1,
  positive denominator. PV=Σ amount/(1+y)^tick. Macaulay duration
  Σ tick×PV_tick/PV; modified duration Macaulay/(1+y);
  convexity Σ tick(tick+1)×PV_tick/[PV(1+y)^2], derivatives with
  respect to per-period yield. No annual conversion, compounding
  convention beyond stated per-period rate, curve, coupon schedule
  inference, yield solving, real bond advice or market access.
* `finance.saved_execution_shortfall_int(side,planned_quantity,decision_price,final_price,fills)`:
  historical/synthetic side "buy" or "sell", positive planned
  quantity and decision price, nonnegative final price; 0–1024 closed
  {quantity,price,fee} fill records, positive quantities, nonnegative
  price/fee, cumulative quantity≤planned. Cost adverse positive on
  both sides, buy sign +1, sell sign −1: fill slippage =
  sign Σ qty(fill_price−decision); opportunity cost =
  sign unfilled_qty(final−decision); fees sum always added.
  Total and fraction of planned decision notional. All monetary fields
  must be consistent units, fees additive amounts; no live order actions,
  costs not supplied are not inferred.
* `finance.hypothetical_drift_turnover_int(weights,gross_returns,target_weights,scale,cost_numerator,cost_denominator)`:
  1–64 nonnegative starting/target weights each sum to positive scale;
  gross return factors nonnegative integer ticks on same scale, total
  resulting value positive. Drifted weight proportional to start
  weight×gross factor; delta = target−drift. One-way turnover = half
  sum |delta| (equals total buys or total sells as weight fraction).
  Nonnegative rational cost per one-way unit (positive denominator),
  hypothetical cost fraction = turnover×rate. No actual orders, asset
  amounts, tax, slippage, cash movements or recommendation.

## Finite scenario allocation screen

* `finance.minimum_variance_weight_grid_int(returns,units,minimum_mean)`:
  2–64 observation rows, 2–6 assets, integer grid units 1–16.
  Enumerate all nonnegative integer vectors summing to units, normalize
  to fractions; retain those whose arithmetic sample mean in supplied
  return ticks≥integer floor. Minimize sample variance (n−1 denominator),
  ties lexicographically smallest entire weight vector in asset order.
  Reports grid candidate/feasible counts, winning vector and sample
  mean/variance; no feasible candidate gives null fields, not a
  recommendation. At most C(21,5)=20,349 candidates. Only supplied grid
  and observations, retrospective finite optimum, no future risk or
  return inference, no trades or investment decisions.

[Editable eleven-operation lab](../examples/finance-wave72/).
