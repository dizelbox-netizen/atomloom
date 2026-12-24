# Wave 52 precise research and planning

Seven new distinct pure operations, no timing/cost/profit or causal guarantees.
All time and numeric fields exact signed int64; widened integer accumulators
are decimal strings; rational results have numerator and denominator strings.
All user row schemas closed, cancellation observed in loops; no partial result.
Group labels are literal decoded UTF-8 strings; these checks are not assertions
about preservation of raw malformed Unicode or escaped surrogate sequences.

- `time.match_event_ticks_minimum_total_lag_int`: sorted nonempty expected/
  observed arrays up to 128 each, nonnegative symmetric max_lag. Monotone
  one-to-one alignment with maximum count then minimum sum of absolute lag.
  Duplicates retain ordinals. Exact objective ties prefer match, skip
  observed, skip expected in DP; no identity/provenance inference.
- `optimization.minimum_maximum_lateness_release_int`: 1–8 jobs with
  release/duration/due, positive duration; nonpreemptive, one machine,
  earliest feasible start in chosen order. Enumerates all orders (lexicographic
  first optimal by ordinal), minimizing signed max lateness. Negative values
  mean finishing early. Returns schedule and widened start/finish strings.
- `metrics.circular_shift_association_exact_int`: arrays same length 2–256,
  every cyclic shift of right against left; exact n*sum(products)-sum(left)
  *sum(right), count absolute values >= observed zero shift, and exact
  fraction. Assumes no significance or dependence calibration; a descriptive
  cyclic reference distribution, not a valid p-value by itself.
- `metrics.stratified_assignment_randomization_exact_int`: ≤16 closed
  block/value/treated rows, block IDs 1–64 UTF-8 bytes. Each block must have
  both arms. Enumerate every assignment preserving per-block treated count;
  statistic sum of block mean contrasts (equal block weight); count abs
  statistic >= observed and exact fraction. No randomization, data provenance,
  exchangeability or causal inference assumed; valid interpretation requires
  an appropriate design. At most 2^16 assignments.
- `metrics.group_binary_error_rate_gaps_int`: 1–1024 group/actual/predicted
  rows, 2–64 groups. Exact confusion counts, true/false positive rates and
  max-min gaps; undefined denominators yield null for the affected rate,
  and any missing group's denominator makes corresponding gap null. Descriptive
  differences, not a fairness finding without context.
- `metrics.stratified_pair_auc_exact_int`: 1–512 stratum/positive/score rows,
  up to 64 strata. Compare only within-stratum positive-negative pairs;
  credit 2 win, 1 tie, 0 loss. Pooled pair-weighted exact AUC, per-stratum
  counts/credit and null on missing pairs; no pairs anywhere refuses.
  No cross-stratum comparison or causal claim.
- `metrics.online_fixed_expert_regret_int`: 1–512 rounds, rectangular
  1–64 nonnegative integer losses each, chosen zero-based ordinal each
  round. Prefix chosen loss minus retrospectively best *single fixed*
  expert's prefix total, lowest ordinal tie. Negative regret allowed.
  No claim the choices were available before outcomes or actionable trading.
  Does not train, select live actions or optimize switching.

`examples/exact-research-wave52/` is a synthetic experiment diagnostic
flat formula in both editable text and portable JSON. It deliberately separates
model comparison, event alignment and the operational schedule; no live
sources, forecasts, or external actions. Independent `check.py` enumerates direct small oracles, extreme integers and
edge cases for all seven operations, then can verify both DSL forms using a
pinned CLI. Verified on the native Wave52 CLI with 110 exact synthetic oracle vectors in both DSL forms and the complete formula fixture.
