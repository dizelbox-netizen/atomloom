# Saved stream replay and observability evidence

These pure, deterministic operations analyze explicit caller-supplied saved or
synthetic events, counts and summaries. They do not read logs, query servers,
operate production alerts, infer causation, establish data completeness,
synthesize unseen observations or claim a service actually met any SLO.
Keys/seeds are nonempty literal decoded UTF-8 strings ≤64 bytes (including
the decoded replacement character if provided by input decoder); no case
folding, locale equivalence or raw lexeme/Unicode-normalization claim.
All records/objects described below are closed. Signed tick arithmetic and
aggregate counts/sums widen before arithmetic; canonical decimal strings
represent exact aggregate values. Rational results are reduced exact
`{numerator,denominator}` decimal strings with positive denominator.
Malformed data/size caps/cancellation refuse whole operation, no partial state.

## Arrival-order event replay

Both replay atoms consume `events:records` ≤1024, in **arrival order**, each
closed event `{kind:"event",key,at:int64,value:int64}` or
watermark `{kind:"watermark",at:int64}`. Watermarks are monotone
nondecreasing, supplied explicitly (not inferred from observed max timestamp).
Duplicate event values/timestamps are separate observations, no dedup or
provenance. Watermark before first is absent. Last watermark null when absent.
State is local to this one replay, no persistent worker, timer or stream I/O.

- **`records.replay_event_time_tumbling_windows_int`**: additional
  `origin:int64`, `width:int64>0`, `allowed_lateness:int64>=0`.
  Exact fixed half-open event-time windows start=origin+
  floor((at-origin)/width)*width, end=start+width (both widened signed
  decimal strings), close_at=end+allowed_lateness.
  On each event, state too_late if prior watermark ≥close_at, late_accepted
  if end≤watermark<close_at, otherwise on_time. Events reaching a closed
  window never reopen it. On each watermark finalize every observed active
  window with close_at≤watermark, sorted key then numeric start, removing
  finalized state. No empty-window creation, and no implicit final watermark.
  Result object `{observations,finalized,open,last_watermark}`.
  Observations in arrival order among events `{ordinal,key,start,end,state}`
  (ordinal indexes all input records). Finalized/open rows
  `{key,start,end,close_at,count,sum}`; count int64, sum signed decimal.
  Finalized adds `watermark_ordinal,watermark`, chronological watermark
  order then key/start. Open sorted key/start.
- **`records.replay_event_time_session_merges_int`**: additional
  `gap:int64>=0`, `allowed_lateness:int64>=0`. Each active key session is
  a maximal set of events with consecutive sorted event ticks separated by
  ≤gap. At an arriving event, combine every active same-key session whose
  closed first..last range lies within gap of the new tick (including
  interior). The candidate contains actual event counts/sums rather than
  invented intermediate ticks. ID of a new session is its first arrival
  ordinal; merging keeps the smallest arrival ordinal and returns sorted
  IDs of previously active sessions merged, including retained ID if any.
  Candidate expires at last+gap+allowed_lateness (exact widened decimal).
  If prior watermark≥candidate expiry, discard current event; otherwise
  accept, state late_accepted if event tick<watermark, on_time otherwise.
  A watermark finalizes/removes every active session with expiry≤watermark,
  sorted key then numeric first. Finalized sessions **never reopen**;
  this explicit active-state policy may split sessions that an unlimited
  retrospective reconstruction would instead connect. No assumptions about
  missing late events. Result `{observations,finalized,open,last_watermark}`.
  Observations `{ordinal,key,first,last,state,session_id,merged_session_ids}`,
  first/last int64 candidate boundaries; dropped session_id null and empty
  merged IDs. Finalized/open
  `{key,session_id,first,last,close_at,count,sum}`; finalized adds
  watermark ordinal/tick; remaining open sorted key/first.

These are stateful *replay calculations* over saved records, not the existing
static session assignment or simple observed watermark audit.

## Rolling exact observed evidence

Rolling operations take `evaluations:array` of ≤128 signed int64 query
ticks, preserve input order and repeated evaluation ticks, use the exact
half-open window **(evaluation−width,evaluation]** with widened exclusive
start. No implied sort, interpolation, extrapolation or event deduplication.

- **`metrics.rolling_slo_burn_exact_int`**: `rows:records` ≤2048 closed
  `{at,total,failed}` typed int64, 0≤failed≤total, duplicate ticks add.
  `width:int64>0` and `allowed_num,allowed_den:int64` satisfying
  0<allowed_num≤allowed_den. This is caller-defined allowed failure fraction
  rather than observed success rate. For each query return records
  `{ordinal,evaluation,start_exclusive,total,failed,failure_ratio,burn_ratio,
  remaining_failure_budget}`, counts decimal strings, exact failure ratio
  failed/total, burn ratio failure ratio divided by allowed fraction.
  Remaining failure budget = total×allowed fraction−failed, may be negative
  or fractional, not rounded number of real requests allowed. Zero total
  means both ratio fields null, budget exactly zero.
- **`metrics.audit_multiwindow_slo_burn_int`**: same rows, evaluations,
  allowed fraction as above, `rules:records` ≤8 unique closed
  `{id,short_width,long_width,threshold_num,threshold_den,minimum_total}`,
  0<short≤long, positive threshold numerator/denominator/minimum. One row
  per evaluation then rule in supplied order
  `{ordinal,evaluation,rule,state,active,short,long}`. Short/long contain
  exact evidence fields as rolling result except ordinal/evaluation.
  If either total<minimum_total, state insufficient and active null.
  Otherwise both burn ratios≥threshold means state active, active=true;
  else inactive,false. Exact inclusive threshold; no real alert emission,
  hold-down, completeness or assumed independent windows.
- **`metrics.rolling_weighted_top_categories_int`**: `rows:records` ≤2048
  closed `{at:int64,key,count:int64}`, count>0,
  `width:int64>0`, `k:int64` 1–32. For each evaluation exactly sum weights
  by key, sort descending exact count then ascending literal key, report
  first min(k,distinct) rows `{key,count}` (decimal string). Output records
  `{ordinal,evaluation,start_exclusive,distinct,total,top}`; empty windows
  distinct=0,total="0",empty top. No statistical estimate or hidden
  unspecified tie truncation.

## Count-Min sketch

For high-volume repeated literal event categories and parallel shard summaries.
Builder rows ≤2048 closed `{key,count:int64}`, positive counts, duplicates
add. Width 2–256, depth 1–8, seed same literal key bounds, explicit zero-based
row index. Hash frame exactly SHA-256 of ASCII
`atomloom-count-min-v1` followed by NUL, row big-endian uint32, seed byte
length uint32, seed UTF-8 bytes, key byte length uint32, key UTF-8 bytes;
index = unsigned big-endian first 8 digest bytes modulo width.
No hidden random seed, crypto identity, collision avoidance or statistical
error probability claim. Counters are exact nonnegative decimal strings
(≤128 digits, canonical no leading zeros). Sketch closed
`{width,depth,seed,total,counters}` with rectangular depth×width matrix,
total decimal nonnegative. Every row sum must equal total when parsed.

- **`metrics.build_count_min_sketch_int(rows,width,depth,seed) -> object`**:
  add each supplied positive count to one hashed counter in every row.
  Empty rows yield all zeros.
- **`metrics.merge_count_min_sketches_int(left:object,right:object) -> object`**:
  require compatible width/depth/seed; add corresponding counters and
  totals exactly, refusing if canonical decimal bound exceeded. Binary
  form directly composes multiple shards by repeated merges. For honest
  compatible input sketches exact result equals build over concatenated
  original observations; no authentication of arbitrary supplied summaries.
- **`metrics.query_count_min_sketch_int(sketch:object,keys:array) -> records`**:
  ≤1024 literal keys, duplicate queries preserve order. For each key report
  `{ordinal,key,estimate}` (minimum hashed counter across rows, exact
  decimal). Honest nonnegative construction/compatible merges ensure
  estimate≥actual observed frequency; collisions may overestimate, unseen
  key may have positive estimate. Structural consistency alone cannot
  prove arbitrary caller-provided counters came from actual observations.

## Weighted Misra–Gries summary

Builder rows as above, capacity 1–128. Maintains ≤capacity residual key
counters and a global exact decrement mass `D`. For a positive weighted
new key with full map subtract delta=min(remaining count, smallest existing
count) from every residual counter, drop zeros, consume delta of the new
weight and add delta to D. Continue if remaining weight positive. Existing
key adds weight directly. This is exactly equivalent to expanding each
weight into its consecutive unit events; no expansion is performed.
Closed summary `{capacity,total,decrements,counters}` with canonical
nonnegative decimal total/decrements/candidate counts ≤128 digits.
Counters are closed `{key,count}` positive residual, distinct keys, output
ascending literal key. Structural invariant:
`total = sum(residual counters) + (capacity+1)*D`.
For honest streams, residual(key)≤true observed count(key)≤residual(key)+D,
with absent residual zero. No claim that all emitted candidates actually
exceed some particular frequency, or that unobserved categories cannot
exist; keys having count>D must be retained.

- **`metrics.summarize_weighted_misra_gries_int(rows,capacity) -> object`**:
  deterministic residual summary with exact input order.
- **`metrics.merge_weighted_misra_gries_int(left:object,right:object) -> object`**:
  same capacity, parse and check closed summaries and mass invariant.
  Process left residual counters in ascending literal key, then right residual
  counters in ascending literal key through the same decrement algorithm.
  Carry both input D masses plus any new decrement mass; total exact sum.
  The lower/upper residual bound is preserved for honest summaries because
  input summaries each lose at most their D per key, and merge elimination
  loses at most additional D per key. A binary merge can be chained in explicit
  order; residual identities and values may depend on grouping/order (not
  an associative canonical summary). No proof caller summaries are honest.
  Canonical decimal caps refuse output overflow; no float or negative count.

The checker includes independent exhaustive 7776 small honest sketch
stream bound cases; the Go suite separately compares weighted MG against
literal unit-event expansion and merge bounds on that finite corpus. The
native dual-DSL checker samples selected small cases, signed boundary
replays and the maximum declared 2048×128×8 SLO input. Those checks
are distinct, not a claim that all exhaustive oracle cases ran through
both native DSLs or a performance guarantee.

See [editable observability replay lab](../examples/stream-observability-wave56/README.md).
It includes two actual shard builds feeding each binary merge and an actual
query depending on merged Count-Min, plus independent window, session, SLO
and category evidence branches. All inputs are explicitly synthetic.
