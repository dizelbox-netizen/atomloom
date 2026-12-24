# Exact multiobjective research and decision diagnostics

Eleven pure finite mathematical tools for caller-supplied result vectors,
criteria and test matrices. No algorithm superiority outside the supplied
test set, choice recommendation, statistical confidence, forecast, success
guarantee or real action. All objective/criterion vectors use signed int64
costs to **minimize** unless EVSI payoffs (maximize); compatible units and
normalization are caller choices. Integer differences/products widen;
rational strings reduced (integer has no slash). Bounded parsing and
enumeration, cancellation in outer loops and before 1 MiB whole output
cap, no partial results.

## Comparison of multiobjective approximations

* `metrics.dominated_hypervolume_contributions_int(points,reference_point)`:
  1–24 points in two or three objective dimensions. Each point must be
  componentwise ≤ reference; equal coordinates allowed (zero volume
  along that axis). Compute union of axis-aligned boxes [point,reference]
  by coordinate-cell decomposition. Hypervolume exact in integer
  objective-units product; per-point exclusive contribution = volume
  only covered by that point and not any other. Duplicates have zero
  exclusive contribution, dominated points likewise (unless identical
  coverage never unique); no inference beyond this reference choice.
* `metrics.directed_additive_epsilon_indicator_int(approximation,reference)`:
  each set 1–128 points, same 1–8 dimensions. For minimization,
  epsilon(A,B)=max_{b∈B} min_{a∈A} max_j(a_j−b_j), signed; negative
  permitted. Return first worst reference ordinal and first minimizing
  approximation ordinal on ties. Nonempty sets required. Not symmetric,
  not multiplicative, no inferred Pareto quality beyond given reference.
* `metrics.inverted_generational_distance_squared_int(approximation,reference)`:
  same nonempty dimension/bounds; average across supplied reference
  vectors of nearest approximation squared Euclidean distance, first
  approximation ordinal on ties. Report all reference matches and mean.
  **Squared-distance** variant, not standard IGD with ordinary distances.
* `metrics.empirical_attainment_query_int(runs,queries)`: 1–32 runs,
  each 0–64 points, 1–128 query vectors, same 1–8 dimensions. A run
  attains query if any point weakly dominates it (≤ every coordinate).
  Empty run counted as nonattaining. Return attaining run ordinals
  and equal-run empirical fraction at each query; not confidence,
  a true attainment distribution or independence assumption.

## Multi-criteria screens

All criterion weights nonnegative int64 normalized by positive sum,
including zero weights where allowed; weights do not imply comparable
units unless caller supplied those. Costs minimized, row ordinals identify
alternatives.

* `decision.weighted_chebyshev_compromise_int(costs,weights,ideal)`:
  1–128 alternatives, 1–8 criteria; every cost ≥ caller's ideal
  vector componentwise. Score max_j normalized_weight_j×(cost_j−ideal_j).
  All exact best ordinals and every score; no further tie break.
  Not automatic ideal or criterion scaling.
* `decision.topsis_vector_normalized_int(costs,weights)`: 2–128
  alternatives, 1–8 criteria. Vector normalization per column by
  sqrt(sum of squares), multiply normalized criterion weights.
  Ideal/nadir are per-column minima/maxima. A zero column contributes
  zero distance. Exact squared weighted normalized distances A to
  ideal, B to nadir; output ranking ratio B/(A+B), which strictly
  orders conventional closeness sqrt(B)/(sqrt(A)+sqrt(B)) without
  approximating square roots. Equal scores dense rank (descending),
  all-zero sum distance gives null ratio and rank. No automatic choice
  of scale, weights or interpretation of score as probability.
* `decision.promethee_linear_net_flows_int(costs,weights,indifference,preference)`:
  2–64 alternatives, 1–8 criteria; per criterion integer
  0≤q<p. Directed improvement d=cost(other)−cost(candidate):
  preference 0 when d≤q, 1 when d≥p, else (d−q)/(p−q).
  Weighted sum; positive/negative mean over other alternatives
  (exclude self), net=positive−negative. Dense rank descending net,
  ties share rank; all flows exact. Linear-preference PROMETHEE II
  variant, no justification for thresholds or weights.
* `decision.electre_concordance_veto_int(costs,weights,veto,concordance_numerator,concordance_denominator)`:
  2–32 alternatives, 1–8 criteria, nonnegative integer veto
  thresholds, rational concordance cutoff in [0,1].
  Concordance sum of weights where cost(a)≤cost(b). Veto if any
  cost(a)−cost(b)>criterion veto (strict; equality not veto).
  Directed outranking iff concordance≥cutoff and no veto. Output
  all nonself ordered pairs, concordance, veto criteria ordinals
  and decision. Veto applies even to zero-weight criteria.
  Cycles, incomparability, mutual outranking permitted: no forced rank.
* `decision.finite_weight_grid_winner_robustness_int(costs,units)`:
  2–32 alternatives, 2–6 criteria and 1–16 units; exhaust nonnegative
  integer weight vectors summing to units (≤20,349 grid vectors),
  each objective weighted sum equivalent after dividing by units.
  For each alternative report unique winner count, tied-or-unique count,
  and fraction of grid wins splitting each tie equally among winners.
  This grid weighting is an explicit finite model, not a probability
  distribution over actual user preferences.

## Information and benchmark evaluation

* `decision.expected_value_sample_information_int(payoffs,prior_weights,signal_weights,scale,information_cost)`:
  1–64 actions × 1–16 states payoff matrix (maximize), nonnegative prior
  state weights positive total. Signal matrix state × 1–16 signals,
  nonnegative integer likelihood weights summing to positive scale
  per state; cost nonnegative in payoff units. Baseline highest
  prior-weighted payoff. For each signal condition by prior×likelihood,
  choose highest posterior-weighted payoff, smallest action ordinal
  on exact ties. Zero-probability signal gives null action/value.
  Probability-weighted post-signal best value, EVSI difference from
  baseline, net EVSI subtract cost. Exact finite expected-value model,
  not an assurance of information value outside these assumptions.
* `metrics.dolan_more_performance_profiles_int(costs,thresholds)`:
  1–256 problems × 2–32 algorithms, positive integer cost for successful
  outcome or null for failure. Zero and negative costs refuse.
  For each problem compare successful cost/best successful cost to
  rational τ≥1, 1–64 strictly increasing thresholds (inclusive tie).
  All-failed problem contributes zero successes at every threshold;
  failed algorithm contributes zero even at very large finite thresholds.
  Denominator remains all problems. Return problem count, all-failed
  count and per-threshold per-algorithm counts/fractions. No censoring,
  runtime measurement, confidence band or claims outside supplied tests.

[Editable eleven-operation decision lab](../examples/decision-wave74/).
