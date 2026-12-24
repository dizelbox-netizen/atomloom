# Finite saved observability and uncertainty diagnostics

Eleven pure algorithms for caller-provided hypothetical recorded evidence:
clock bounds, constrained timestamps, declared trace structure, stage
sensitivity, uncertain coverage, counters and symptom/outage bounds.
No actual monitoring, data collection, access to corporate records,
network, external action, safety certification or inferred root cause.
Existing parent/trace leaf/overlap profiles, exact nested exclusive ticks,
single-wrap counters, clock residuals, generic difference constraints/
critical path, censored latency/SLO and polling diagnostics are not aliases
of these contracts.

IDs/operation names are exact nonempty UTF-8 strings≤128 bytes excluding
U+FFFD. Numeric fields exact signed int64 except specified decimal outputs.
No floating arithmetic. Cancellation and output caps refuse whole calls.
All uncertainty envelopes are sharp only under the independent/declared
constraints below, not confidence intervals.

## Tight clock and event intervals

Clocks/events 1..32 rows {id,lower,upper}, distinct IDs, closed signed
integer bounds lower≤upper. Anchor a zero reference; construct difference
constraints and exact big-integer all-pairs shortest upper bounds. Each
marginal endpoint and queried difference bound is attainable in some
feasible integer assignment of the complete system, not necessarily all
extrema simultaneously. Negative cycle yields feasible=false and null
results, not a minimal inconsistent subset or data repair. Malformed
constraints refuse. No time-zone or physical-clock inference.

- **bound_saved_message_clock_offsets_int**: 0..128 known directed
  observations {from,to,send,receive,min_delay,max_delay}; local send/
  receive ticks signed, 0≤min_delay≤max_delay. Global time=local+fixed
  unknown offset for that clock. Each pair imposes
  min_delay≤receive+offset_to−send−offset_from≤max_delay. Returns
  sorted clock offset bounds in decimal strings. All messages share these
  same fixed offsets; no clock drift, latency distribution, authentication
  or actual clock synchronization.
- **tighten_saved_event_time_lag_bounds_int**: 0..128 constraints
  {from,to,min_lag,max_lag}, min≤max signed. Query rows {from,to}≤128 in
  supplied order. Bounds on difference event_to−event_from, including
  signed reverse or self-pair constraints. Return sorted tightened event
  bounds and queried lag bounds decimal strings; exact wide differences.

## Trace dependency and structure

- **audit_critical_path_stage_reduction_sensitivity_int**: durations1..32
  in 0..10^12, reductions array same size, 0≤reduction_i≤duration_i.
  ≤256 distinct arcs {from,to} zero-based valid different node indexes,
  DAG required. Each stage waits for all predecessors and takes its
  declared duration, unlimited parallel capacity; duration sum along a
  path from any root gives completion. Baseline max completion and
  lexicographic witness root-started path (shorter prefix first); for each
  individual stage recompute after its reduction holding others constant,
  report improvement and new path. Ties same ordering, paths may stop
  at a non-sink when zero-duration continuation doesn't change maximum.
  No wall-clock trace inference, combined-reduction claim, actual
  performance guarantee or causal explanation.
- **audit_declared_immediate_child_span_contract**: saved spans≤128
  {id,parent,operation}, parent null for root or ID, distinct span IDs.
  Known-parent cycles refuse; missing parent reported as orphan. Rules≤64
  distinct {parent_operation,child_operation,min,max}, 0≤min≤max≤128.
  Per saved parent with rule, count exact immediate known child operations,
  include IDs, missing/excess counts invalid. Unexpected child operation
  under any parent operation with declared rules also invalid. Parent
  operations without rules unconstrained. Missing parents separately
  invalidate global valid. No claim additional unsampled spans did not
  exist, no root-cause implication.
- **bound_uncertain_child_exclusive_wall_ticks_int**: known parent
  [start,end), start≤end signed. ≤128 children
  {start_lower,start_upper,end_lower,end_upper}, all within parent,
  each closed ordered bound and feasible start≤end. Entries independent
  and zero-duration children permitted. Max union covered is union of
  outer [start_lower,end_upper); minimum union is union of mandatory
  [start_upper,end_lower) when nonempty (otherwise choose zero-duration
  at overlap). Both attainable simultaneously across independent children.
  Parent minus respective union gives exclusive tick envelope, decimal
  strings incl width beyond int64. Not sum of child durations; no actual
  exclusive CPU work inference, synchronization or child dependency.

## Counter evidence

- **bound_modular_multiwrap_counter_deltas_int**: modulus int64≥2;
  ≤128 independent pairs {start,end,before,after,max_increment} with
  start<end, 0≤values<modulus, max_increment≥0. Assume no reset, monotone
  nonnegative increments, exact modulo observations. Residue
  (after−before) mod modulus; possible increments residue+k×modulus
  ≤ explicit bound. Output first/last possible increment, wrap-count
  endpoints floor((before+delta)/modulus), integer possibilities count
  as decimal strings, no continuous-interval interpretation of discrete
  possibilities. Infeasible row retained with null values. Rate bound
  not inferred from time, no unreported resets.
- **reconcile_explicit_counter_reset_epochs_int**: samples2..128
  {tick,value}, nonnegative int64 values, distinct ticks. Resets≤128
  {tick,before,after}, each side known nonnegative integer or null,
  distinct ticks strictly inside observed time range and never at sample
  tick; max_rate nonnegative int64. Sort evidence by tick, split at
  every sample/reset, no increment attributed to reset discontinuity.
  Between resets assume nondecreasing bounded counter 0..MaxInt64,
  cumulative increment≤max_rate×tick span (uniform per-tick bound).
  Two known endpoints require exact valid increment or conflict; one
  missing endpoint min0 and max additionally bounded by known ending
  value or remaining headroom at known start; both missing min0 and
  max bounded by rate×span and MaxInt64. Return each segment's endpoint
  evidence, known flag, sharp decimal lower/upper increments, summed
  bounds and equality flag exact. Unknown endpoints are not treated as
  zero. Assumes declared resets complete, independent reset sides
  unconstrained; no hidden wrap or unobserved epoch inference.

## Latency and symptom uncertainty

- **bound_paired_latency_interval_changes_int**: pairs1..128 distinct IDs
  {id,before_lower,before_upper,after_lower,after_upper}, nonnegative ordered
  latency int64 intervals, signed threshold. Paired change after−before
  exact signed bounds. Strictly above threshold guaranteed / possible only /
  excluded; counts guaranteed and possible (includes guaranteed). Median
  bounds from medians of respective all lower/all upper endpoints, even
  count average exact rational string. Independent intervals; not
  unpaired population delta or statistical confidence.
- **bound_missing_binary_symptom_jaccard_int**: windows0..128 {left,right},
  binary 0 absent/1 present/−1 unknown, no imputation. Each unknown freely
  0 or1. Exact min/max intersection and union counts, and sharp rational
  Jaccard intersection/union bounds over only positive-union completions.
  Minimum chooses every possible union and only forced intersection;
  maximum chooses all possible intersection and unavoidable nonintersection
  union, handles no possible intersection. zero_union_possible separate;
  null bounds if every completion has zero union. Missing observations
  not treated as absence. Association only, not causality.
- **bound_paired_symptom_onset_leads_int**: incidents1..128 distinct IDs
  {id,left_lower,left_upper,right_lower,right_upper}, closed signed
  onset intervals, independent. Lag right−left, decimal wide bounds;
  strict positive lag left precedes, negative right precedes, zero tie.
  Counts guaranteed vs possible precedence separately, possible ties and
  exact mean lag envelope reduced rational strings. Possible counts may
  overlap. No inferred incident identity, causation, confidence or diagnosis.

## Discrete outage reconstruction

**bound_discrete_outage_ticks_with_transition_budget_int**: status array
1..128, each 0 up,1 down,−1 unknown; maximum transitions int64
0..length−1, adjacent status change count inside this sequence only.
Dynamic programming over position, previous state and changes used,
min/max down slots over all completions consistent with known observations
and budget. Returns lexicographically smallest lower and upper witness
sequences separately (0 before1); feasible=false with null values if
none. No assumption beyond observed slots, no interpolation of real time,
no initial/final external transition or independence claim about failures.
