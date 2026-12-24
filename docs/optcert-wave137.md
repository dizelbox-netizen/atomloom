# Bounded exact optimization plans and certificates (Wave 137)

Eleven pure operations on supplied finite models only. No production solver,
financial/service decision, resource mutation or general unbounded optimum is
claimed. All objectives minimized except explicitly named maximization;
indices zero-based; integer wire values are signed int64 (no floats or bool).
Closed nested schemas; numerical common bounds ±1,000,000 unless tighter
below. Rational input objects exactly numerator and denominator, integer
numerator ±1,000,000 (0..1,000,000 for nonnegative ports), denominator
1..1,000,000. Rational outputs canonical reduced strings. Invalid type,
lower bound or malformed shape yields Invalid, exceeded upper/work/output
bounds Limit; Canceled on context stop. No partial optimum returned.

## 1. optimization.bounded_integer_linear_program_int

Inputs lower, upper integer vectors dimension 1..8, each ±1,000,000 and
lower≤upper; constraints 0..32 records exactly coefficients (same
dimension, ±1,000,000), rhs ±1,000,000; objective same dimension.
Every row denotes dot(coefficients,x)≤rhs. Enumerates the inclusive finite
integer box (product≤200,000). Return found, minimum exact dot product,
point lexicographically first among optima, feasible_count of distinct
integer points. Infeasible gives false, null minimum/point, zero count.
This differs from the existing rational bounded LP.

## 2. optimization.bounded_integer_biobjective_nondominated_witnesses_int

Same box and linear constraints, objectives precisely two integer
coefficient vectors. Return found and distinct nondominated objectives
minimizing both, sorted ascending first then second, point first
lexicographic witness for each pair. Equal pairs collapsed, dominated
pairs omitted; cap 8,192 distinct feasible objective pairs, not just
frontier length. Infeasible empty array. A true finite feasible-set
projection, not a rank over externally supplied candidate records.

## 3. optimization.enumerate_minimal_integer_infeasible_constraint_subsets_int

Same integer box, at most 12 constraints. Determine feasibility for every
subset of constraints within fixed nonempty box: each feasible point
supplies a satisfied mask, propagate support to submasks. Return
full_feasible and every inclusion-minimal infeasible subset, ascending
numeric mask and ascending row ordinals. Minimal = deletion of any
single retained constraint restores feasibility. No unbounded integer
implication or claim of minimal cardinality among incomparable subsets.

## 4. optimization.audit_rational_farkas_infeasibility_certificate_int

Nonempty inequalities A x≤b with 1..8 **free real** variables and at
most 32 rows. Inputs constraints and same-length nonnegative rational
multipliers λ. Return lambda_a and lambda_b exact; valid iff λᵀA=0
and λᵀb<0. Negative multipliers are invalid input. A valid certificate
proves contradiction in this declared real system, hence integer
infeasibility too; a failed supplied certificate does not establish
feasibility or imply existence/nonexistence of another certificate.

## 5. optimization.audit_bounded_linear_primal_dual_optimality_certificate_int

Minimize cᵀx over real x with A x≤b, lower≤x≤upper. Same dimension and
integer constraint bounds as #1 without enumeration cap. Inputs point
rational signed vector x; nonnegative rational row_dual λ, lower_dual μ,
upper_dual ν. Lagrangian uses λ(Ax−b)+μ(lower−x)+ν(x−upper):
stationarity c+Aᵀλ−μ+ν=0; dual bound −λᵀb+μᵀlower−νᵀupper.
Return primal_feasible, dual_feasible, complementary, valid (all three
and zero objective gap), row_slack, lower_slack, upper_slack,
stationarity, primal_objective, dual_bound (null unless stationarity
holds), algebraic_candidate_bound and algebraic_gap (diagnostics only,
even for invalid certificate). Complementary requires every multiplier
times corresponding slack zero; feasibility checked separately.
No automatic optimization or empirical claim.

## 6. math.audit_total_unimodularity_minor_witness_int

Input rectangular integer matrix 1..6 rows and 1..6 columns. Inspect every
nonempty square minor increasing size, numeric row mask, numeric column
mask. Return totally_unimodular, tested_minors and first nonunit
determinant witness rows, columns, determinant (exact signed integer
string), null witness iff every minor is 0, 1 or −1. This validates the
finite supplied matrix only, not a general transformation or generic
determinant alias.

## 7. optimization.minimum_cost_lower_bounded_directed_circulation_int

Inputs balances length 1..12, signed ±1,000,000, sum zero; arcs 0..24
records from,to valid node ordinals; lower,upper integers 0..1,000,000,
lower≤upper; signed cost ±1,000,000. Balance convention outflow−inflow
equals supplied balance. Parallel and self arcs allowed, including
negative-cost cycles; each arc individually bounded, so no unbounded
cycle objective. Enumerate inclusive integer flows (product≤200,000),
minimize sum flow×cost, lexicographic tie in original arc order.
Return found/cost/flows, null cost/flows if infeasible. Empty arc list
valid. Exact finite directed transshipment, not bipartite transport.

## 8. graph.maximum_hoffman_circulation_cut_deficit_int

Same balances and arcs, omit cost. For every node subset S compute
b(S)−outgoing_upper(S)+incoming_lower(S), where arcs crossing the cut
in indicated direction only. Maximize, including empty subset with
zero deficit; equal maximum smallest numeric subset mask. Return
feasible_cut_conditions iff no strictly positive deficit,
maximum_deficit, subset, balance_sum, outgoing_upper, incoming_lower.
Finite exhaustive cut conditions decide existence of a feasible
bounded real/integer network circulation under the stated integer
balances/arcs. No actual transport, availability or demand guarantee.

## 9. optimization.minimum_cost_generalized_assignment_resource_capacities_int

capacities 1..8 integers 0..1,000,000; choices 1..12 job arrays, one
entry per machine, null forbidden or exactly resource/cost with
nonnegative resource and signed cost within common limits. Assign each
job once to allowed machine with summed machine resource≤capacity.
Minimize total cost, ties lexicographic machine ordinal vector.
Return found, cost, assignment, resource_used; null all witness fields
if infeasible. All jobs are validated before computing the full Cartesian choice count. An empty choice row implies infeasible even when a prefix alone exceeds the cap; malformed later rows still refuse. Cartesian allowed choices preflight cap 200,000 and
recursive visits cap 1,000,000; no partial results. Unlike ordinary
assignment or unrelated makespan, capacity and consumption both
machine-specific and the objective is total declared costs.

## 10. optimization.minimum_cost_two_stage_finite_scenario_integer_recourse_int

plans 1..64 records capacity integer vector dimension 1..8 (0..1e6)
and signed cost. scenarios 1..32 records probability rational strictly
positive (sum exactly one), options 1..64 per scenario with required
nonnegative integer vector same dimension and signed cost.
First-stage plan chosen once for all declared scenarios; for each
scenario choose a feasible recourse option required≤capacity, min
cost and first ordinal tie. Reject plan as infeasible if any
scenario lacks option; no hypothetical perfect-information policy.
Minimize first-stage cost plus probability-weighted recourse cost,
ties first plan ordinal. Output found, plan, minimum_expected_cost,
recourse selected option ordinals, plans per-plan evidence with
feasible, expected_total_cost (null when infeasible), recourse array
(null per missing scenario). All infeasible yields false/null top
witness. Capacities shared by alternatives, not accumulated across
mutually exclusive scenarios; probabilities caller-supplied, no
prediction or real-world optimality.

## 11. optimization.maximum_violated_binary_knapsack_cover_cut_int

weights 1..18 strictly positive integer≤1e6, capacity 0..1e6,
point rational vector 0≤x_i≤1 and sum weight_i*x_i≤capacity.
Enumerate every inclusion-minimal cover C with sum weights>capacity
and deleting any item yields ≤capacity. Valid binary inequality
sum x_i≤|C|−1. Return found only if strictly positive violation,
maximize exact sum x_i−(|C|−1), ties smallest numeric inclusion
mask. Output violation, cover sorted ordinals, rhs, cover_weight,
fractional_load. If none positive, found false, violation "0",
empty cover, null rhs/weight. No assertion of all cut classes or
unrestricted LP relaxation closure.

## Verification and editable Lab

examples/optcert-wave137 includes explicit synthetic input JSON,
eleven-step editable JSON and Loom formulas and full exact expected
output. Independent Python reference uses exhaustive box/assignment/
flow enumeration and complete scenario recourse combinations, permutation
determinants and direct rational certificate arithmetic. Actual
oracle-only 115 positives and exact fixture, 180 circulation vs cut
pairs and 81 enumerated candidate fractional vectors (LP feasible
subset independently validates returned cuts against all binary
feasible points). Native dual 115/22 planned, direct fixture/refusal,
nonmutation and cancellation test source prepared, not executed.
