# Exact finite experimental-design models (Wave 134)

These eleven independent stock candidates operate on explicit synthetic or caller-supplied finite designs, not live experiments. They perform exact rational and integer calculations, and return structured evidence. They do not establish scientific, causal, clinical, statistical-significance or regulatory conclusions. Validity of the declared sampling, covariance, response-probability and intersection-mass models is outside the operation.

Entries have revision 1.0.0, pure effect and object output. Integers are signed int64 wire values, not floats or booleans; table/array/object shapes are closed and bounded. Rational inputs use exactly `{"numerator": n, "denominator": d}`: integers 0≤n≤1,000,000, 1≤d≤1,000,000 with n≤d for probabilities. Outputs use canonical reduced rational strings. Indices are zero based. Missing or incompatible values return Invalid; field/array upper bounds or work caps return Limit, lower bounds and invalid shapes return Invalid. Whole-operation cancellation returns Canceled; there is no partial optimum or probability output on refusal.

## 1. design.audit_crossover_period_carryover_balance_int

Inputs treatments (2–8) and sequences (1–128 records, each exactly sequence, count). Sequence length 1–8, common length, treatment ordinals 0..treatments−1, count 1..1,000,000. Output subjects, period_counts[period][treatment], carryover_counts[from][to], period_uniform and ordered_carryover_uniform. Adjacent identical treatments count; no wraparound. The latter boolean compares **all** ordered cells incl. diagonals to the first diagonal count; this is a uniformity test, not a claim of canonical crossover statistical balance. Example two AB and two BA yield period rows [2,2], carry [[0,2],[2,0]], period_uniform true and ordered_carryover_uniform false.

## 2. design.minimum_cost_crossover_sequence_allocation_int

Inputs treatments (2–8), candidates 1–16 exact records sequence, maximum (0–64), cost (0–1,000,000), subjects (0–64), period_target 1–8 rows of treatment counts each 0..subjects, carryover_target square each count 0..8×subjects. All sequence lengths equal period rows. Search nonnegative integer counts within maxima, exact subjects and both matrices; minimize declared additive cost, ties lexicographically smallest count vector in candidate order. Output found, cost, counts; no feasible allocation yields false and null values. Search visit cap 200,000 returns Limit before any answer. No inferred randomization assignment or experimental efficacy.

## 3. metrics.balanced_split_plot_error_strata_int

Input observations[A][R][B] rectangular, each size 2–8, integer observations ±1,000,000. A whole-plot treatments, R whole plots per A, B common subplot treatments per whole plot; one supplied value per subplot. Standard finite balanced decomposition. Output arrays in fixed order A, whole-plot error, B, A×B, subplot error: sum_squares, degrees_of_freedom, mean_squares; f_ratios in A,B,AB order with corresponding whole/subplot denominator, null if denominator zero. No inferred random-effects variance, independence, significance, confidence interval or missing-data fit.

## 4. design.incomplete_block_treatment_information_int

Inputs treatments 2–8, blocks 1–64 arrays of 1–16 treatment ordinals (repeats allowed), contrasts 1–64 vectors length treatments, entries ±1,000,000. For each block k with multiplicity vector n add diag(n)−nnᵀ/k. Return exact information matrix, connectivity components (shared block co-occurrence, sorted ordinal), contrast rows with estimable boolean. A contrast must sum zero within every component; if estimable, anchor first treatment in each component at zero, solve reduced information and return cᵀC⁻c variance_multiplier. Otherwise null. This is a design multiplier, not a variance estimate or real sampling inference.

## 5. design.finite_mahalanobis_rerandomization_distribution_int

Inputs covariates 2–16 units, 1–4 common dimensions ±1,000,000; assignments 2–1024 distinct binary allocation vectors, all with same nontrivial treated cardinality; threshold nonnegative rational. Compute each treated minus control mean difference, center by equally weighted declared allocation-table mean, exact population covariance using divisor assignments count. Singular covariance refuses. Output mean_difference, covariance, distances_squared (centered Mahalanobis quadratic form), accepted input ordinals inclusive threshold, accepted_mass, minimum/maximum. The supplied distinct rows alone define finite equally weighted support; no all-allocations coverage promise, no generated RNG or clinical design claim.

## 6. metrics.declared_joint_max_t_tail_masses_int

Input statistics 1–4096 equal-length rows, 1–32 columns, integers ±1,000,000,000, observed explicit row ordinal. For each column output observed_absolute, raw_mass of inclusive absolute tail, max_t_mass of inclusive max-across-columns absolute tail. Divisor supplied row count (duplicates keep mass). Output assignments count and rows. No exchangeability assumption verified and no general multiplicity-control claim from this saved table.

## 7. metrics.closed_testing_complete_intersection_masses_int

Inputs hypotheses 1–8, intersections exactly all nonempty bit masks 1..2^n−1 once, records mask/mass with declared rational probability. Output rows in hypothesis order: hypothesis, adjusted_mass=max over containing masks, all maximizing_masks ascending. Exact complete coverage required; no missing intersection guessed. These are supplied-model closure values, not empirical inference or proof of valid local tests.

## 8. metrics.declared_graphical_alpha_recycling_trace_int

Inputs masses and alpha equal-length arrays 1–8, rational probabilities; initial alpha sum≤1. transitions square probability matrix with zero diagonal and row sum≤1. At each step remove smallest ordinal unremoved with mass≤current alpha (inclusive even zero), transfer its alpha through outgoing weights to remaining neighbors, entering residual in discarded total. For remaining j≠k update g_jk=(g_jk+g_ji*g_ik)/(1−g_ji*g_ij) using prior graph; denominator zero gives zero, removed nodes and diagonal zero. Return rejected list, trace of rejected, alpha_before, transferred, discarded, alpha_after, transition_after; final_alpha, initial_total, remaining_total, discarded_total. Conservation is exact; no assertion of valid empirical p-values, procedural error control, or real decision.

## 9. probability.finite_binary_play_winner_urn_distribution_int

Inputs initial two strictly positive integer ball counts ≤1,000,000, success_probabilities two probabilities, steps 0–16. At each abstract step select A/B with current ball proportions, Bernoulli response with supplied arm probability, add selected arm ball on success else other arm ball. Exact distribution grouped by assigned_a, success_a, success_b in lexicographic order; include positive-mass rows only and total_mass=1. No sample generation, clinical recommendation, treatment effect or learning guarantee.

## 10. probability.finite_multiarm_staged_selection_mass_int

Inputs probabilities 2–4, stages 1–4 records draws and thresholds arrays matching arms; each draw count 1–4, threshold 0–16. Independent declared binary responses. Each currently active arm accrues supplied draws and successes; at end of stage remove arms whose cumulative successes below threshold, no reopening. Final surviving arms with largest cumulative success fraction all winners incl exact ties. Empty survivors yields no winners. Output outcomes sorted by numeric survivor mask then winner mask, arrays of ascending ordinals with exact mass, total_mass and expected_draws. At most 50,000 distinct next-stage states and 200,000 recursive visits across calculation; cap whole refusal. No real intervention, sequential stopping efficacy, expected real clinical success, significance or treatment recommendation.

## 11. design.minimum_cost_contrast_estimability_augmentation_int

Inputs contrasts 1–16 nonempty vectors dimension 1–6, existing 0–32 vectors, candidates 1–12 records row and nonnegative cost ≤1,000,000; entries signed ±1,000,000. Exhaust every inclusion mask, require all contrast vectors lie in span of retained design vectors using exact rational rank equality. Minimize summed declared costs, then number of new rows, then numeric inclusion mask. Output found, cost, selected ordinals, rank_before and rank_after; no possible augmentation yields null cost and rank_after, empty selected. Not a real sample-size, covariance/power or minimum physical-run guarantee.

## Verification

See examples/experiment-wave134 for an editable eleven-step finite model bundle, explicit input and independent expected output. The Python standard-library reference uses exhaustive candidate counts and subsets, determinant-based linear solves, direct mean decomposition, complete event-path enumeration for tiny urn and staged samples. Actual source-only oracle run: 114 finite positives and exact fixture, plus 16 contrast-augmentation subsets and 36 urn mass-conservation cases; native dual JSON/Loom (114 positive and 19 refusals), cancellation and direct fixture tests prepared but **not run**. This source overlay registers nothing in the central catalog until reviewed and natively integrated.
