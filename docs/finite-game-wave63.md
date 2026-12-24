# Exact finite game and coalition analysis (Wave63)

Eight pure operations for explicit mathematical payoff and coalition tables.
No external action, bidding, trading, financial or behavioural recommendation,
automatic decision or inferred preferences. Results are exact for these finite
models only; actual participants may not follow modeled incentives, payoff
tables may be inaccurate, and mixed/correlated strategies are not predictions.
All matrix entries and characteristic values are signed int64; arithmetic
widens to exact reduced rationals (canonical decimal integer or
numerator/positive denominator as a string). Matrix/coalition ordinals
zero-based. Malformed inputs, size limit or cancellation cause whole refusal.

## Two-player normal-form games

Payoff matrices are nonempty rectangular row-major arrays, 1–6 actions per
player, exact integer entries. Row chooses row index, column chooses column
index, each player maximizes its own stated payoff. General-sum operations
take two matrices of identical shape; zero-sum takes the row payoff and
implicitly the column payoff is its exact negation (even MinInt64 widened).

- **`math.solve_zero_sum_game_exact_int(payoffs:array) -> object`**
  finds exact minimax equilibrium in mixed strategies. Row solves
  max v subject to nonnegative p, sum p=1 and p^T A_col≥v for every
  column; column solves the corresponding row problem of −transpose(A),
  yielding q and opposite value. Both optimal values must agree.
  Vertex enumeration: one equality and every candidate combination of
  dimension−1 active inequalities, solve exact rational square systems,
  skip singular sets, require all inequalities, choose best objective.
  Degenerate vertices repeated harmlessly; ties choose lexicographically
  smallest complete rational strategy (numeric, not textual). The feasible
  hypograph is unbounded below in v but has an attained finite optimal
  vertex; both players' constraints checked. Result
  `{value,row_strategy,column_strategy}` strings/arrays of rational strings.
- **`math.audit_pure_nash_profiles_int(row_payoffs,column_payoffs)`**
  enumerates every pure profile. Nash iff neither unilateral pure deviation
  has strictly higher payoff (equal best responses allowed). Pure Pareto
  efficiency iff no other pure profile weakly improves both payoffs and
  strictly improves at least one. Output
  `{pure_equilibria,pure_pareto_profiles}`, each row-major profile
  `{row,column,row_payoff,column_payoff}` (payoffs int64), equilibrium
  rows additionally pure_pareto_efficient. Empty Nash set accepted.
  Pure Pareto only, not mixed strategy efficiency or welfare ranking.
- **`math.eliminate_strict_pure_dominance_int(row_payoffs,column_payoffs)`**
  starts with all strategies, finds a row strictly better for row player
  against *every* active column, analogously column strategies. Simultaneous
  rounds use pre-round active sets for both players, remove all strategies
  strictly dominated by an active pure strategy, smallest ordinal
  dominator witness (may itself be removed that round, still active
  before removal). No weak or mixed-strategy dominance. Returns
  `{remaining_rows,remaining_columns,rounds}` with ascending ordinals
  and round `{rows:[{strategy,dominated_by}],columns:[...]}`. Survivors
  need not themselves be Nash or rationalizable in mixed strategies.
- **`math.maximize_correlated_equilibrium_welfare_int(row_payoffs,column_payoffs)`**
  exact finite correlated equilibrium maximizing sum of stated expected
  payoffs (not a policy/value judgment). Further cap each side ≤3 and
  total outcomes ≤6. Nonnegative joint p(i,j), sum=1. For every recommended
  row i and alternative j, sum over columns c of
  p(i,c)(A(i,c)−A(j,c))≥0; analogously column incentive constraints.
  Zero recommendation probability yields zero incentive sum. Optimize
  linear welfare over this finite compact feasible polytope using exact
  vertex enumeration and choose smallest numeric lexicographic row-major
  probability vector among optimal vertices. No assumption a real
  coordinator exists or is trusted. Return `{joint_strategy,row_payoff,
  column_payoff,welfare}`, matrix of exact rational strings and exact
  expected payoffs. 
- **`math.audit_mixed_strategy_regret_int(row_payoffs,column_payoffs,row_weights,column_weights)`**
  takes one nonnegative int64 weight per action, each side sum>0; normalize
  exact to probabilities, independent product distribution (not correlated).
  For each side compute expected payoff for every pure deviation holding
  other side fixed, expected current payoff, all best responses in ascending
  ordinals, and exact nonnegative regret = best−current. Result
  `{row,column,is_nash}`; each side object
  `{strategy,pure_deviation_payoffs,expected_payoff,best_responses,regret}`.
  is_nash iff both regrets zero, sufficient because payoffs are linear in
  unilateral mixed deviations. Not an empirical regret estimate.

Vertex enumeration has explicit 20,000 active-set cap (whole limit refusal),
exact singular checks and cancellation between bounded combinations. The
current shape caps fit that work bound; no approximate heuristic fallback.

## Transferable-utility cooperative games

The characteristic function is a single array of length 2^n, n=2..10,
index is bitmask of coalition membership (bit i is player i), v(empty)=0,
and arbitrary signed int64 v(S) for all nonempty S including grand coalition.
No monotonicity, superadditivity, convexity or welfare assumptions.
All coalition excesses use convention v(S)−sum allocated utilities to S
(positive means modeled blocking coalition under transferable utility).
Allocation may be negative unless otherwise stated.

- **`math.cooperative_shapley_allocation_int(coalition_values)`**:
  exact marginal contribution weighting, sum over S not containing i
  [|S|! (n−|S|−1)! / n!] × (v(S∪{i})−v(S)).
  Result `{allocation,grand_value}` rational strings. Efficient for
  v(empty)=0, not necessarily core feasible; no inference of fairness
  beyond the defined Shapley axiom model.
- **`math.audit_cooperative_core_allocation_int(coalition_values,allocation)`**:
  exact allocation array length n, each canonical rational string ≤128
  bytes, reduced integer or numerator/positive denominator, no decimal,
  exponent, leading zero, plus sign, or non-reduced forms. Efficiency gap
  = v(N)−sum(allocation), may be positive/negative; maximum_proper_excess
  is max over nonempty proper S (may be negative). List every positive
  blocking coalition in ascending mask (members ascending) with exact
  excess. Result `{allocation,grand_value,allocation_sum,efficiency_gap,
  maximum_proper_excess,blocking_coalitions,in_core}`, blocking rows
  `{mask,members,excess}`. in_core iff efficiency gap zero and no positive
  proper excess, including singleton rationality. Exact encoded report
  capped 1 MiB, whole limit refusal if oversized.
- **`math.minimum_nonnegative_least_core_slack_int(coalition_values)`**:
  n=2..4, v(N)≥0; minimize epsilon≥0 with allocation x_i≥0,
  sum x=v(N), sum_{i∈S} x_i + epsilon≥v(S) for every nonempty proper S.
  Exact vertex enumeration on this bounded allocation simplex and
  epsilon epigraph; objective attained at a vertex, lexicographically
  smallest numeric allocation on tie. This is a **nonnegative-slack,
  nonnegative-allocation variant**, not the conventional least core that
  may allow negative epsilon or unrestricted allocations. If unconstrained
  max excess is negative, epsilon remains zero. Always feasible under
  specified bounds with sufficiently large slack. Result
  `{allocation,epsilon,core_audit}`; core_audit uses the same unrelaxed
  efficiency/positive excess convention above. No real settlement or
  payment is made.

See [editable finite-game laboratory](../examples/finite-game-wave63/README.md).
Actual Shapley/least-core allocation arrays flow to independent core audit
atoms. Python references use independent forward elimination/back-substitution,
direct 2x2 payoff-line intersections, direct pure comparisons, direct
permutation-average Shapley, and exact coalition enumeration. Native
verification is separate from source-only reference execution.
