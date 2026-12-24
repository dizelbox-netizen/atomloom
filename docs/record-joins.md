# Compound-key joins on record arrays

Use `records.join_left@1.0.0`, `records.join_inner@1.0.0`,
`records.join_full@1.0.0`, `records.join_semi@1.0.0` and
`records.join_anti@1.0.0` to combine
local record arrays. Each accepts `left: records`, `right: records`,
`left_keys: array` and `right_keys: array`. The lists name one to eight
distinct top-level fields on each side. Match fields by corresponding
position; the two sides need not share field names. Key components must
be strings or exact int64 values. There is no coercion; missing and null
components are invalid.

| Operator | Result |
|---|---|
| Left | Every left row wrapped as `{left,right}`; absent right is null. |
| Full | Every left row and then unmatched right rows, wrapped as `{left,right}`; missing side is null. |
| Inner | Only matching left rows, wrapped as `{left,right}`. |
| Semi | Original left rows that have at least one right match. |
| Anti | Original left rows that have no right match. |

Results follow the left input order and preserve repeated left rows.
Left, inner and full reject a duplicate right key instead of choosing a record
arbitrarily or multiplying matches. Semi and anti only test membership,
so duplicate right keys do not affect their result. These pure operations
allow at most 4,096 rows per side and 1 MiB of serialized input and output
respectively. They do not read from or modify a database.
The [inventory example](../examples/full-inventory-reconcile) keeps
missing and unexpected observations visible on both sides without
interpreting a missing count as zero.

```sh
go run ./cmd/atomloom run examples/composite-record-join/flow.loom.json --input examples/composite-record-join/input.json
go run ./examples composite-record-join
```

The fixture enriches two orders from `north`, leaves the `south` order
unmatched, and keeps the string form of 9223372036854775807 separate from
the integer. The existing single-field `records.join` stays unchanged.

## Predict coverage and expansion without joining

`quality.join_coverage@1.0.0` and `quality.join_expansion@1.0.0` take
`left:records`, `right:records`, `left_keys:array`, and `right_keys:array`.
Pairs match by the position of the field in the key lists; key values
are exact strings or int64 values, never coerced. Both operations return
only aggregate counts, not keys or row payloads.

Coverage reports total rows and rows matched on each side, plus the
numbers of distinct matched, left-only and right-only keys. Expansion
reports the row counts of hypothetical relational inner, left and full
joins and the largest product for a single matched key. A key occurring
three times on the left and twice on the right contributes six inner
rows. Those rows are not allocated. In particular, this estimate does
not imply that the materializing join accepts duplicate right keys.

The [offline example](../examples/join-preflight/flow.loom.json) has two
unmatched keys and predicts 6 inner, 7 left and 8 full rows.

### Match effective-dated compound keys

`records.match_keyed_validity_int@1.0.0(events, intervals, key_kinds)`
requires an explicit 1–8 element array of component types (string,
int64, or bool). The closed event record contains `key` (an array
matching that arity and exact component types) and signed int64 `at`.
The closed interval record contains `key`, signed int64 `start`
and `end`, with start < end. Empty event and interval collections
are valid. Keys use exact typed JSON array framing, not delimiter
concatenation. String key components are nonempty literal UTF-8 of
at most 256 bytes, with no normalization or case folding; U+FFFD
is conservatively refused because malformed surrogate escapes can
also decode to it. The compact encoded key is limited to 4,096 bytes.

All input rows are validated first. Any overlapping half-open intervals
for the same key, including duplicates and overlaps for unqueried keys,
refuse the entire operation; touching ranges are allowed. Distinct
keys do not interact. Each event is matched only when start ≤ at < end,
using exact signed comparison without subtraction. Output is in original
event order (duplicates retained) with `event_ordinal` (zero-based),
`state` (matched, gap, unknown_key), and `interval_ordinal` (original
zero-based supplied interval ordinal), `start`, `end`. The last three
are null when unmatched. Gap means the key occurs in the interval
input but no supplied interval contains the tick; unknown_key means
no interval has that key. Never extend the latest interval past its end.

At most 4,096 events and 4,096 intervals, and 1 MiB compact output.
Malformed, conflicting, oversized or canceled inputs produce no
partial result. The operation uses only the caller-supplied ranges;
it does not establish timestamp or source truth, historical record
availability, interval completeness, or absence of future leakage.
See [the synthetic editable example](../examples/keyed-validity-match/README.md).

### Effective-dated intervals and occurrence alignment

These pure operations use only supplied data: closed records, each
collection ≤4,096 rows, compact JSON output ≤1 MiB, nonempty literal
string keys ≤256 UTF-8 bytes (U+FFFD conservatively rejected), zero-based
ordinals, exact signed int64 ticks. Malformed, over-limit, conflicting
or canceled inputs refuse without a partial result.

- `records.build_keyed_validity_int(events,end)`: event key/at, explicit
  signed int64 terminal end; each at < end, unique key/tick. Sort by key
  then tick, return key/event_ordinal/start/end where end is next event
  for that key or terminal end. All intervals half-open, no inferred
  state before first supplied event; caller must justify extending last
  observation to end.
- `records.match_keyed_interval_containment_int(children,parents)`:
  closed key/start/end, start < end, half-open. Any overlap among same-key
  parents refuses even unqueried groups, touching accepted. For each
  child in original order, return child_ordinal, state contained
  (fully within one parent), crossing (any positive overlap but no
  single parent contains entire child), gap (known key, no overlap),
  unknown_key. parent_ordinal only for contained; otherwise null.
- `records.align_occurrences_by_key(left,right)`: closed key records,
  duplicates allowed. Pair the nth occurrence on each side of the same
  key in original input order. Output all left ordinals with nullable
  matching right ordinal, followed by unmatched right ordinals in
  original right order (left ordinal null), plus key. This is ordinal
  matching by declared key, not evidence of identity.

No source access, record-availability verification, or registry mutation.

### Deterministic data transformations

All six transformations are pure, with closed input schemas where specified,
maximum 4,096 input and output rows, 1 MiB compact JSON output, zero-based
ordinals. Literal names and keys are nonempty valid UTF-8 ≤256 bytes
(U+FFFD conservatively refused). Inputs containing arbitrary decoded JSON
have a 1 MiB compact input cap. No mutation, fabricated observations,
partial results or external actions on error or cancellation.

- `records.cartesian_dimensions(dimensions)`: closed name/values
  records, 1–16 unique names; each values array 1–128 exact distinct
  scalar null/bool/int64/string (empty string allowed, ≤256 UTF-8 bytes,
  reject U+FFFD). Return one object per Cartesian combination, last
  declared dimension varying fastest, preserve declared value order.
  Product >4,096 refuses before generation; useful explicit test grids.
- `records.merge_sparse_fragments(rows)`: closed key/fields objects.
  Each fragment and resolved key has at most 128 top-level fields.
  Sorted output key/fields; exact structural duplicate field values
  accepted, unequal values conflict and refuse (including null versus
  non-null). Fields are unioned, not recursively merged, null is present.
- `records.materialize_sequence_grid_int(first,last,rows)`: inclusive
  signed int64 domain first ≤ last, ≤4,096 ticks. Closed sequence/payload,
  unique sequence inside domain. Output one row per tick ascending:
  sequence, present Boolean, payload (null missing, also permitted as a
  genuinely present value). Wide arithmetic bounds count, no wrap.
- `records.explode_parallel_arrays(rows,fields)`: rows may contain other
  fields; select 1–16 unique named array fields. Within each row their
  array lengths must agree (empty valid). Output row_ordinal,
  element_ordinal, values object containing matching selected elements.
  No padding or invented elements; other fields not copied.
- `records.scatter_by_ordinal(rows,size)`: size exact int64 0–4,096,
  closed ordinal/value records with unique ordinal in [0,size).
  Produce fixed-length positional records ordinal/present/value, with
  missing versus supplied null distinguished.
- `records.split_intervals_by_boundaries_int(intervals,boundaries)`:
  closed exact signed int64 half-open start/end intervals, start < end;
  at most 4,096 strictly increasing exact signed boundary ticks. Split
  only at strict interior cuts; original interval order, pieces ascending.
  Return interval_ordinal, zero-based piece, start/end. Touching cuts at
  endpoints are ignored, overlaps of distinct inputs are retained.

### Materialize and organize record payloads

These six pure transformations preserve supplied decoded JSON rows (no
mutation or external writes). Every input array of rows ≤4,096 and
combined compact input and output ≤1 MiB. Ordinals are zero-based unless
specified. Field names and string keys used for selection are nonempty
literal UTF-8 ≤256 bytes, U+FFFD conservatively refused. Malformed,
conflicting, oversized or canceled input refuses entirely.

- `records.materialize_ordinal_alignment(left,right,pairs)`: input rows
  are records, pairs are closed left_ordinal/right_ordinal records
  (exact int64 in side range or null; not both null). Every input row
  must occur exactly once on its side, no duplicate or omitted ordinal.
  Output in explicit pair order with both ordinals and original left/right
  row objects (null unmatched). Project these two ordinal fields from
  an audited alignment report before invoking. No implicit key match.
- `records.factor_common_fields(rows)`: top-level fields present with
  exact structurally equal values in every input row become `shared`
  object; `residual` contains each original record minus shared fields,
  preserving order, including empty records. Merge disjoint shared and
  residual fields to reconstruct decoded rows. Missing differs from
  explicit null; no recursive lifting; ≤128 fields per input record.
  Empty rows yields empty shared object and residual list.
- `records.top_per_group_int(rows,group_field,score_field,limit)`:
  distinct named group and score fields; exact string group and exact
  signed int64 score, limit 1–4,096. Sorted groups, descending score
  within group, equal scores preserve original ordinal. Output up to
  limit per group with group, one-based rank, original ordinal, row.
  Does not break ties by undeclared fields or infer a winner's value.
- `records.interleave_batches(batches)`: up to 32 closed source/rows
  records, unique literal source labels, total supplied rows ≤4,096.
  Round robin declared batch order, skipping exhausted batches, returns
  source, within-batch ordinal and original row. No asynchronous fetch.
- `records.merge_sorted_runs_int(runs,field)`: up to 32 arrays of
  records, total rows ≤4,096, each sorted nondecreasing exact signed
  int64 named field. Refuse unsorted runs. Merge ascending score; equal
  score tie by original run ordinal, then row ordinal. Return
  run_ordinal, row_ordinal, original row.
- `records.nest_children_by_key(parents,children,parent_key,child_key)`:
  string identity fields, parent keys unique. Return parents array in
  original order, each ordinal/row and children list of ordinal/row
  in original child order, plus explicit orphans array in original
  child order when no matching parent. No dropped or multiplied child
  records, and no inferred referential truth beyond given keys.

### Explicit sampling, partitioning and sparse representations

Seven pure transformations preserve decoded row values without external
writes, inferred data or randomized behavior. Arrays of records or drawn
ordinals ≤4,096, compact JSON input/output ≤1 MiB; zero-based ordinals.
Field names nonempty literal UTF-8 ≤256 bytes (U+FFFD conservatively
refused). Malformed, oversized/conflicting or canceled input refuses
without a partial result.

- `records.gather_ordinal_plan(rows,ordinals)`: every ordinal is an exact
  signed int64 in range. Output in supplied draw order, including repeats,
  with draw_ordinal, source_ordinal and original row. Empty plan valid;
  no generated randomness or sampling inference.
- `records.partition_ordinal_mask(rows,mask)`: exact Boolean mask of equal
  length. Return selected and rejected arrays of ordinal/row, both in
  original order, every row once.
- `records.compress_equal_runs(rows)`: maximal adjacent structurally
  equal entire row objects encoded as closed count/row records with
  positive exact int64 count. Missing and null distinct, order retained.
- `records.expand_equal_runs(runs)`: inverse for canonical runs (closed
  count/row, positive count, no adjacent equal row objects). Return
  repeated rows in order, no more than 4,096 total. No mutation of rows.
- `records.partition_by_time_boundaries_int(rows,field,boundaries)`:
  named exact signed int64 field, ≤4,095 strictly increasing signed cuts.
  Produce one record per bucket including empty buckets, bucket ordinal,
  start/end bounds (null for unbounded ends), and original ordinal/row
  entries in caller order. Cuts define half-open bins; equality belongs
  to next bin. No inferred time units or row availability.
- `records.to_sparse_columns(rows,fields)`: ≤128 distinct selected names
  (order retained), output closed row_count/columns object. Each column is
  field/ordinals/values; ordinals ascending for present fields, values
  aligned (including explicit null). Missing fields omitted from that
  column. Empty selected list and rows supported; at most 65,536 present cells.
- `records.from_sparse_columns(table)`: inverse on that explicit closed
  representation, exact row_count 0–4,096, ≤128 unique fields, ordinals
  strictly increasing in range, equal ordinal/value lengths, ≤65,536
  cells. Return records in original row positions with no unobserved
  fields added. Reconstructs only the declared selected fields, not
  other fields dropped by selection.

### Reversible row-layout and compound-key transforms

Pure transformations over supplied decoded records. Input arrays and
output rows ≤4,096, compact input row arrays and output ≤1 MiB,
ordinals zero-based. Declared names nonempty literal UTF-8 ≤256 bytes
(U+FFFD conservatively rejected). Invalid/conflicting/oversized inputs
or cancellation refuse without partial results. No row mutation.

- `records.rename_fields_simultaneous(rows,mappings)`: ≤128 closed
  from/to string mapping rows; from and to each unique. Apply to every
  present field simultaneously, preserving unmapped fields and exact
  values. Missing source fields remain absent. Swaps allowed, any actual
  output field collision refuses even if values equal.
- `records.pack_extra_fields(rows,fields,extras_field)`: ≤128 unique
  retained field names (none equal reserved extras_field). Each row must
  lack reserved field. Retain present named fields, place all other
  present fields into nested extras object, including empty object.
  Missing and explicit null preserved.
- `records.unpack_extra_fields(rows,extras_field)`: strict inverse,
  each row has reserved extras object. Lift its fields into the top
  level and remove extras field; any collision with retained fields
  or reserved name refuses. No precedence or recursive merge.
- `records.enumerate_row_windows(rows,width,stride)`: exact int64
  1–4,096 widths and strides. Complete contiguous windows only, start
  at original ordinal 0 then advance by stride. Each output is first,
  exclusive end, and original raw rows. No padding or partial windows.
- `records.encode_compound_keys(rows,fields,kinds)`: declared 1–8 unique
  ordered fields and same-length exact kinds string/int64/bool/null.
  Each field must exist and match its kind (null is explicit).
  String components valid UTF-8 ≤256 bytes, empty allowed, U+FFFD
  refused. Return array of compact canonical JSON tuple strings (Go
  JSON string escaping, including escaped &/< /> and Unicode line
  separators), ≤4,096 bytes each. Exact signed integers and typed
  tuples avoid delimiter and type collisions; duplicate keys preserved.
- `records.decode_compound_keys(keys,fields,kinds)`: strict inverse for
  that same schema. Each key must decode to exact typed components and
  re-encode byte-identically to the canonical representation, rejecting
  whitespace, alternate escapes, exponent/fraction integers, malformed
  surrogates and wrong arity/types. Reconstruct only the declared
  selected fields, not other fields in the original row.


### Exact numeric and categorical feature transforms

Pure caller-specified data transforms, no learned policy, execution of
financial action or proof of chronology/freshness. Each row or input
array ≤4,096 entries, compact output ≤1 MiB, zero-based ordinals.
Declared names and keys nonempty literal UTF-8 ≤256 bytes (U+FFFD
conservatively refused), signed int64 exact. Invalid, conflicting,
oversized or canceled inputs refuse without partial result.

- `records.allocate_integer_budget_int(weights,total)`: nonempty
  nonnegative int64 weights, at least one positive, nonnegative int64
  total. Allocate floors of exact proportional quotas, then remaining
  units to largest exact remainders (equal remainder by lower original
  ordinal). Returns ordinal/allocation, nonnegative exact int64 sum
  equals total; no rounding overflow, external spend, or optimal
  allocation claim for other objectives.
- `records.assign_threshold_bins_int(rows,field,edges)`: named int64
  field, at most 4,095 strictly increasing int64 edges. Return ordinal,
  bin zero-based, lower/upper (null unbounded); half-open bins, equality
  goes into next bin. No inferred or fitted threshold.
- `records.encode_categories(rows,field,categories)`: ordered distinct
  literal string categories, empty string allowed, ≤256 UTF-8 bytes.
  For selected field, emit ordinal/state/code; missing and explicit null
  distinct with null code. Present string must be a dictionary member,
  code is exact zero-based index; unknown refuses. Empty dictionary
  valid for only missing/null fields.
- `records.decode_categories(codes,field,categories)`: inverse for
  selected field, closed ordinal/state/code with ordinal equal to input
  position, missing/null state requires null code, value requires exact
  in-range int64 code. Returns absent, explicit null or decoded string,
  not other omitted fields. Use same explicit ordered dictionary.
- `records.rebase_group_values_int(rows,baselines)`: both closed key/value,
  nonempty string key and int64 value; unique nonzero baseline per key,
  every row must have baseline. Output ordinal and reduced exact
  rational ratio (value/baseline; numerator/denominator decimal strings,
  positive denominator). No fitting, baseline inference or return claim.
- `records.exact_lag_features_int(rows,lags)`: closed key/at/value
  signed int64 ticks and values, unique key/tick, 1–32 unique positive
  exact tick lags, ≤65,536 row×lag cells. Per original ordinal, array
  of {lag,value} in declared lag order; match exact same-key at−lag,
  null when absent or subtraction falls below MinInt64. No nearest
  imputation or source availability/leakage guarantee.

### Grouped feature transformations

Pure transforms of supplied records, ≤4,096 input rows, compact
output ≤1 MiB, zero-based ordinals. Exact signed int64 values/ticks;
nonempty literal string grouping keys and field names ≤256 UTF-8
bytes (U+FFFD conservatively refused). No source truth, availability,
statistical inference, profit claim or state mutation. Malformed,
conflicting, oversized or canceled inputs refuse without partial results.

- `records.group_frequency_table(rows,group_field,category_field)`:
  distinct named fields, group string, category literal string (empty
  allowed ≤256 bytes), missing and explicit null distinguished. Output
  group/state/value/count sorted by group, state missing/null/value, then
  literal UTF-8 value. Every row contributes once.
- `records.group_first_last_change_int(rows)`: closed key/at/value,
  unique key/tick, group events need not arrive sorted. Sorted key
  output count, first_ordinal/last_ordinal, first_value/last_value
  (earliest/latest tick), delta exact signed wide decimal string last
  minus first. No guessed change between observations.
- `records.group_running_distinct(rows)`: closed key/item string, item
  empty allowed ≤256 UTF-8 bytes. Original row ordinal, cumulative
  distinct count for that key, first_occurrence Boolean. Caller row order
  is the sequence, not inferred temporal order.
- `records.assign_group_sessions_int(rows,max_gap)`: closed key/at,
  nonnegative signed int64 gap. Stable sorted ticks within each key,
  duplicates retained. New zero-based session when consecutive gap
  strictly exceeds max_gap, exact widened comparison (no overflow).
  Output in original row order ordinal/key/session/session_start;
  gap equality stays in same session, duplicate ticks share session.
- `records.group_interval_integral_int(rows)`: closed key/start/end/value
  signed int64, half-open start < end. No overlaps within a key
  (touching allowed, duplicates refuse), gaps not imputed. Sorted key
  output count, covered_duration and integral (sum value×duration) as
  exact wide decimal strings, signed integral. No assumed units.
- `records.group_value_shares_int(rows)`: closed key/nonnegative
  int64 value. Group sum exact wide decimal string, output ordinal,
  group_total, share reduced exact rational (decimal-string numerator
  and positive denominator), null if group sum zero. No normalization
  beyond these supplied nonnegative values.

### Explicit group features, strata and interval allocation

Six pure transformations on supplied closed record shapes. At most
4,096 input/output rows, compact output ≤1 MiB, exact signed int64
values/ticks. Nonempty literal string keys/strata ≤256 UTF-8 bytes,
U+FFFD conservatively refused. Ordinals are zero-based unless explicitly
rank positions. Malformed, conflicting, over-limit or canceled inputs
return no partial result. No external source, inferred availability,
sampling independence, statistical validity or payment action.

- `records.assign_stratified_folds(rows,fold_count)`: rows each stratum
  string, fold_count 2–128; independently cycle folds 0…k−1 per stratum
  in caller order. Return original ordinal, fold, stratum_ordinal.
  Balances counts within each stratum only, does not group related
  records or guarantee independent validation samples.
- `records.group_rank_intervals_int(rows)`: key/value records.
  Ascending value ranks within each group; ties receive same inclusive
  first/last one-based rank positions (not dense ranks), group_count
  and original ordinal. Exact integer compare, no forced tie breaking.
- `records.group_pairwise_deltas_int(rows)`: key/value records.
  For each same-key earlier/later original ordinal pair, emit earlier,
  later, exact signed decimal-string delta later minus earlier.
  Ordered by earlier then later ordinal, preflight total ≤4,096 pairs
  or refuse; no sampling, no chronology beyond caller order.
- `records.group_cumulative_shares_int(rows)`: key/nonnegative value.
  Original row order yields cumulative group sum and group_total as
  exact wide decimal strings, share reduced exact rational with
  positive denominator (null if group total zero). Includes current row.
- `records.interpolate_missing_group_values_int(rows)`: closed key/at/value,
  value signed int64 or explicit null; unique key/tick. Return original
  ordinal, state observed/interpolated/unbracketed, exact reduced
  rational value (null unbracketed), left/right original endpoint ordinals
  (only for interpolated). Strictly bracketed nulls use linear interpolation
  between nearest supplied non-null neighbors within same key; no extrapolation,
  no implicit data availability, learned fitting or leakage guarantee.


### Inverse reconstruction and bounded window selection

Six pure operations consume supplied decoded rows; no external writes,
imputation or source provenance claim. Each row collection ≤4,096,
compact output ≤1 MiB. Input arbitrary payload collections capped
at 1 MiB where copied. Names nonempty literal UTF-8 ≤256 bytes, U+FFFD
conservatively refused. Ordinals zero-based; malformed, conflicting,
over-limit or canceled input refuses without partial result.

- `records.reassemble_parallel_arrays(rows,row_count,fields)`: inverse
  of selected exploded arrays, explicit row_count 0–4,096, 1–16 unique
  field names. Closed row_ordinal/element_ordinal/values entries,
  ordered by row ordinal and contiguous element ordinals starting zero
  within each row. values has exactly selected names, ≤65,536 cells.
  Output one row per original ordinal, selected arrays only, including
  empty arrays for omitted row ordinals. No guess about undeclared data.
- `records.reassemble_interval_pieces_int(pieces)`: closed exact signed
  half-open interval_ordinal/piece/start/end records, ordered contiguous
  interval ordinals from zero and piece ordinals from zero within interval.
  Pieces must touch exactly. Return start/end per supplied interval.
  Reconstructs only supplied validated pieces, no guarantee omitted
  terminal pieces were present in an external original.
- `records.unfactor_common_fields(data)`: closed shared object and
  residual records representation from factor_common_fields. Merge
  disjoint shared/residual fields per row, ≤128 combined fields;
  any collision refuses even equal values. Empty residual valid only
  with empty shared. Values and row order preserved.
- `records.merge_sparse_column_tables(tables)`: 1–32 closed row_count/
  columns objects, equal exact row_count 0–4,096; ≤128 total unique
  field names, strict column field/ordinals/values with increasing in-range
  ordinals and equal ordinal/value lengths, ≤65,536 present cells.
  Return merged sparse table preserving input table and column order;
  never override colliding columns or invent rows.
- `records.pivot_sum_int(rows,columns)`: declared 1–128 unique columns
  in caller order, closed key/column/signed int64 value rows. Unknown
  column refuses. Sorted observed keys, cells array in declared column
  order with column/count/sum; exact widened decimal-string totals from
  all supplied duplicates, null sum when no cell observation, actual zero
  stays "0". At most 16,384 key×column cells or refuse; no assumed units.
- `records.select_rows_in_windows_int(rows,field,windows)`: named exact
  signed int64 tick field, closed start/end windows with start < end,
  interpreted half-open. Every window output in caller order with
  window_ordinal and selected entries (original ordinal/row) in original
  row order. Empty windows/results allowed, repeated/overlapping windows
  deliberately repeat memberships. At most 1,048,576 row×window checks,
  65,536 total memberships, compact output limit. No chronology or
  observation-availability inference beyond supplied ticks.

### Candidate matching, rule classification and checked patches

Pure transforms over supplied rows. Each input array and output records
≤4,096, compact result ≤1 MiB. Literal keys, tags, names and fields
nonempty UTF-8 ≤256 bytes (U+FFFD conservatively refused); ordinals
zero-based. Exact integers, no source truth, identity, causal, or
authorization inference. Malformed, conflicting, oversized or canceled
inputs refuse without partial results or input mutation.

- `records.range_join_int(points,ranges)`: closed key/at points and
  key/start/end ranges, all exact signed int64, start < end, half-open.
  Output all matching point_ordinal/range_ordinal in original point then
  range order; duplicate/overlapping ranges retained, unmatched yields
  no pair. ≤1,048,576 point×range comparisons and ≤4,096 matched pairs.
- `records.join_nearest_keyed_int(left,right,tolerance)`: closed key/at
  points, nonnegative int64 distance cap. Match each left to nearest
  supplied same-key right tick in either direction, exact wide
  difference; ties choose smaller right tick then earliest original
  right ordinal. Right reuse allowed. Return left_ordinal/right_ordinal/
  distance (right and distance null unmatched), distance int64 within cap.
  ≤1,048,576 comparisons. No past-only availability/leakage guarantee.
- `records.match_scalar_templates(rows,templates)`: each template
  record ≤16 fields, exact null/bool/int64/string scalars (empty string
  allowed). Omitted field is wildcard, explicit null requires present
  null. Empty template matches every row. Match all template conditions
  by structural equality; return original row/template ordinal pairs.
  ≤1,048,576 row×sum(max(1,template field count)) checks and ≤4,096 pairs.
- `records.classify_integer_rules(rows,rules)`: 1–128 closed name/
  conditions records, unique name, 1–16 closed field/min/max conditions
  per rule (unique named fields, inclusive int64 min ≤ max). All referenced
  fields must contain exact int64 in every row. First matching rule in
  declared order whose conjunction holds wins; output ordinal/rule/
  rule_ordinal, null rule and rule_ordinal when unmatched. ≤1,048,576
  row×total condition checks. No inferred classification validity.
- `records.match_tag_sets(left,right,numerator,denominator)`: closed tags
  arrays with ≤128 distinct nonempty literal string labels; explicit
  rational Jaccard threshold 0≤numerator≤positive denominator, exact
  signed int64. Empty/empty has similarity 1, empty/nonempty 0. Output
  qualifying left/right ordinal and intersection/union counts; exact
  comparison by widened cross-products, all matches in caller order.
  Work cap left×right×max(1,largest tag count) ≤1,048,576.
- `records.apply_checked_field_patches(base,key_field,patches)`: unique
  string base identity via named field, preserve original row order.
  Sequential closed key/field/before/after patches, cannot change identity.
  Each before/after is closed present(bool)/value(any decoded JSON);
  absent requires null value, present null differs from absence. Each before
  must exactly equal current field state, including earlier supplied patches.
  Unknown key, stale state or malformed patch refuses entire result.
  Combined compact input ≤1 MiB. No mutation to supplied base, no
  external commit or concurrency guarantee.

### Explicit edit plans, row references and rolling cardinality

These six pure operations consume bounded decoded JSON (1 MiB input and output; 4096 rows, patches, pairs or mapping entries), with cancellation and no partial result. Names and identifier fields use nonempty exact UTF-8 strings up to 256 bytes, excluding U+FFFD; payload values are decoded JSON, not original raw bytes.

- `records.build_checked_field_patches`: same unique string-key set in both snapshots, ignoring row reorder. Emits actual field changes in original before-row order then lexicographic field order, excluding the key itself. Each patch includes `key,field,before,after`; cells have `present,value`, with absent represented by false/null. Exact decoded structural comparison distinguishes absent, null, false and zero.
- `records.invert_checked_field_patches`: validates closed patch and cell schemas, forbids editing the named key field, reverses sequence and swaps cells. A syntactically valid inverse is not proof that a supplied original edit plan applies to a base.
- `records.expand_match_pairs`: takes closed zero-based `left_ordinal,right_ordinal` rows, emits ordinal and both referenced full records, preserving order and repeated links. Out-of-range references are errors.
- `records.factor_representative_rows`: emits `representatives` in first-occurrence order and `mapping` of zero-based representative ordinals, based on canonical JSON representation, preserving exact decoded row values. `records.expand_representative_rows` reverses this representation; rejects duplicate or unused representatives, out-of-order first references and out-of-range indexes.
- `records.group_rolling_distinct_count`: for each input row counts distinct exact null/bool/int64/string values in the last width (1–4096) occurrences of its group, including the current row. Returns original ordinal, count and window_count; groups independent, missing value refused, original order determines windows (not timestamps).

See [editable examples and independent oracle](../examples/data-transform-wave14/README.md). Nothing is committed or transmitted; these represent caller-supplied data and do not establish source truth.

### Membership deltas, sparse contingency counts and rolling group windows

Pure bounded decoded JSON, 4096 rows/output entries and 1 MiB combined input/output (separate limits); cancellation aborts without partial result. Identifier/group strings are literal nonempty UTF-8 up to 256 bytes, excluding U+FFFD.

- `records.diff_membership_sets` takes closed {key,members} snapshot rows with the same unique string-key set, each member array a unique string set of at most 256 labels. Emits changed keys in before order with sorted added and removed values. `records.apply_membership_deltas` accepts closed {key,added,removed} deltas, checks each unique key is known, removed labels currently exist and added labels do not; disallows overlap, preserves base key order and sorts members. These checks concern supplied changes, not complete snapshot identity; other untouched labels may differ.
- `records.cross_tabulate_scalars` returns sparse {row,column,count} cells in first observed tuple order for two required named fields, typed null/bool/int64/string categories. No missing/null conflation; no empty cells invented. Scalars bounded at 4096 serialized bytes.
- `records.group_rolling_extrema_int` returns original ordinal, minimum/maximum exact signed int64 values, their earliest original ordinals for ties, and window_count over last width (1–4096) group occurrences including current row, independent per group.
- `records.group_rolling_change_count` counts transitions between adjacent typed scalar values within the same group occurrence window, not global transitions or missing data. Width 1 always gives zero changes.
- `records.group_coalesce_intervals_int` accepts closed {key,start,end} nonempty signed half-open intervals, merges overlapping or touching intervals for each key, returning sorted key/start unions and ascending original constituent ordinals. No arithmetic subtraction, no inference of time availability.

See [editable examples and independent oracle](../examples/data-transform-wave15/README.md). All windows use supplied original ordering; no claim of provenance, leakage prevention or real-world timing.

### Interval geometry and group transitions

All six pure transforms bound each rows input/output to 4096 and combined input and result JSON separately to 1 MiB; cancellation and invalid inputs abort without partial output. Group keys and field names are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Intervals are closed records {key,start,end}, nonempty half-open signed int64 ranges.

- `records.match_keyed_interval_overlaps_int` emits every nonempty same-key intersection in left then right original ordinal order with both zero-based indexes and exact intersection start/end; touching is not overlap. Pair work limited to 1,048,576.
- `records.subtract_keyed_intervals_int` subtracts same-key union of blockers from each candidate, emits surviving pieces by candidate ordinal and ascending start, with no row for full removal. Candidate/blocker pair work limited to 1,048,576.
- `records.assign_interval_lanes_int` assigns zero-based lanes per key, in ascending start and original ordinal tie order, choosing the lowest released lane (end ≤ start). Uses minimum lane count for processed intervals, or fails at 1,048,576 lane checks. Returns original ordinal order. No actual scheduling or resource allocation.
- `records.group_hysteresis_int` uses explicit low < high, initial boolean for each group, activates at v ≥ high, deactivates at v ≤ low, retains state inside deadband; returns ordinal, active, changed including first transition against initial.
- `records.group_value_transition_pairs` emits each change from previous same-group observation with original before/after ordinals and typed scalar values. First observation has no pair, and repeated values update predecessor.
- `records.group_materialize_value_runs` retains exact per-group contiguous runs of typed null/bool/int64/string values and original ordinals; output order follows first observation of each run. Missing value is refused in both scalar transforms; serialized scalar ≤4096 bytes.

See [editable examples and independent oracle](../examples/data-transform-wave16/README.md). No timestamps, source completeness, provenance or predictive claims are inferred.

### Multi-source weighted evidence and quality profiles

Six pure bounded transforms (4096 records per input/output, 1 MiB combined input and result separately); no partial result on invalid input or cancellation. Group/key/source/field labels are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Scalar values are typed null/bool/int64/string with serialized cap 4096 bytes.

- `records.resolve_weighted_scalar_votes` takes closed {key,source,value} observations and explicit unique {source,weight} rows (1–32 sources, weight 1–1,000,000), unique key/source pair. Returns key in first occurrence order, resolved flag, value (null also when abstaining), best and observed weight, tied flag. Unique greatest weight must meet positive min_weight (≤ declared total); missing sources do not vote. This is not validation of truth or source independence.
- `records.source_overlap_matrix` takes closed {key,source} observations with no duplicate pair and explicit unique source list (1–32). Returns each unordered pair in declared list order with intersection, union and individual counts, including empty declared sources. No evidence of catalog completeness.
- `records.match_weighted_field_evidence` compares explicit fields (1–16 unique {field,weight} rows, same weights as votes); scalar comparisons only when both values present, null equals null, absent never matches. Emits pair ordinals, matched and comparable weight, and matching fields in caller order, for matched weight ≥ min_weight. 1,048,576 maximum pair-field comparisons; 4096 emitted pairs. No identity proof.
- `records.match_mutual_best_pairs_int` consumes closed {left_ordinal,right_ordinal,score} candidate rows, unique nonnegative signed ordinal pair and signed int64 score. Emits only unique highest-score candidate at both endpoints, with original pair ordinal and score; any endpoint tie abstains. Not a global maximum-weight assignment.
- `records.group_field_presence_patterns` counts joint patterns over 1–16 declared unique fields in each group: M missing, N explicit null, V present non-null including containers; output key, pattern, count in first combination occurrence order.
- `records.keyed_numeric_change_vectors_int` takes two snapshots with the same unique string-key set and 1–16 declared fields that must be exact int64 in every row; emits key in before order and changes in declared field order including equal values, before/after exact ints and widened signed decimal delta string. 32768 row-field cells per snapshot.

See [editable examples and independent oracle](../examples/data-transform-wave17/README.md). These operations process supplied records only; no real source access, persistence, truth or prediction.

### Reproducible experiment grids and actual group splits

Six pure operations, 4096 records per input/output, 1 MiB combined input and result separately; cancellation/invalid input abort without partial output. Identifiers are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Experiment score rows are closed {case,variant,score} with exact signed64 score and unique declared case/variant pair. Rosters are nonempty ordered unique labels, max 32 variants and 4096 case×variant cells.

- `records.materialize_experiment_grid_int` creates complete declared case-major/variant-minor grid, absent cells score=null and present=false; no imputed scores.
- `records.pair_experiment_scores_int` requires all declared cases to have both named distinct variants (only those two allowed); returns case, left, right scores in case order. Project away case for closed paired-statistic inputs.
- `records.compare_experiment_win_matrix_int` produces each unordered variant pair in roster order with wins/ties/losses on jointly provided cases, missing count for at least one absent score. Direction explicit higher_is_better.
- `records.case_regret_vectors_int` returns case/variant grid, observed score, best supplied score and widened nonnegative decimal regret; missing score gives null regret, wholly unobserved case gives null best. Direction explicit, not a claim about unavailable variants.
- `records.materialize_group_fold_split` uses caller-supplied unique closed {group,fold} assignments (fold 0–127), selected holdout_fold, and named group field on rows. Every row needs an assigned group; returns train/holdout arrays of {ordinal,row} in original order, unused assignments permitted. No automatic data leakage diagnosis.
- `records.select_stratified_quota_sample` uses unique closed {stratum,count} quota records, nonnegative counts totaling ≤4096, globally unique IDs and explicitly named stratum field. Unknown stratum or insufficient rows for a quota is refused. Ranks by SHA256 of ASCII domain `atomloom:stratified-quota:v1` plus NUL then namespace, stratum, ID each framed with eight-byte big-endian byte length and UTF-8 bytes. Sort digest ascending then literal ID, takes exact quota, output in declared quota order as {ordinal,row}. Deterministic membership under row permutation, no randomness or unbiased-sampling promise.

See [editable examples and independent oracle](../examples/data-transform-wave18/README.md). These transformations do not train, evaluate external data, select a winner or establish statistical significance, expected profit or leakage prevention.

### Explicit ordinal lineage and reproducible record fingerprints

Six bounded pure transforms, 4096 entries per table/array and 1 MiB combined input and result separately; cancellation and invalid inputs fail without partial output. Field labels are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD.

- `records.compose_ordinal_lineage` composes two closed {from,to} unique ordinal edge tables with declared source/middle/target counts (0–4096). Each matching path yields {source,middle,target} in first-edge then matching second-edge input order. Multiple paths to a pair remain explicit; dangling valid endpoints yield no path.
- `records.propagate_lineage_labels` takes source labels (typed scalar null/bool/int64/string, serialized ≤4096 bytes), unique {from,to} links with bounded ordinals and declared target count. Emits every target in ordinal order, linked source ordinals in link input order, and unique scalar labels in first-link order, including explicit empty arrays when unlinked.
- `records.partition_json_byte_batches` greedily partitions contiguous rows into maximal compact Go JSON array batches whose actual serialized length ≤ max_bytes (2–1 MiB, brackets/commas/escaping included). Returns start_ordinal inclusive, end_ordinal exclusive, json_bytes and rows; an individually oversized row is refused. Empty input produces no batches.
- `records.fingerprint_selected_fields` hashes selected decoded JSON fields in unique declared order (1–16). Preimage is ASCII domain `atomloom:selected-fields:v1` + NUL followed by stock Go JSON compact array of closed {field,present,value} cells with canonical sorted object keys and standard Go HTML escaping. Missing differs from explicit null, unselected fields do not participate. Output original ordinal and lowercase SHA256; not authentication, raw source hash or proof of provenance.
- `records.find_compound_key_collisions` reports duplicate typed scalar tuples (required fields 1–16; explicit null allowed, absence refused) with tuple key and original ordinals. First tuple occurrence order, no collapsing mixed scalar types.
- `records.profile_functional_dependencies` groups by required determinant tuples, tracks distinct dependent tuples for explicit nonoverlapping determinant/dependent field lists (1–16 each). Emits determinant, first_dependent, first_ordinal, first_conflict_ordinal (null when none), count and distinct_dependents in first determinant order. Evidence from supplied rows only, not a database-schema proof.

See [editable examples and independent oracle](../examples/data-transform-wave19/README.md).

### Dictionary-encoded fields and saved observation age

Six pure operations, maximum 4096 input/output rows or dictionary entries and separate 1 MiB combined input/result caps. Invalid input or cancellation aborts without partial output. Identifiers literal nonempty UTF-8 up to 256 bytes excluding U+FFFD.

- `records.pack_dictionary_field` removes one declared field from copied residual rows, returns closed {field,dictionary,codes,rows}; dictionary stores distinct exact decoded JSON values in first-occurrence order, zero-based codes; null code denotes **absent** field, dictionary null denotes **present null**. `records.unpack_dictionary_field` reverses canonical representations only, rejects residual field collision, duplicate or unused dictionary members, out-of-range or out-of-order first references. Comparison based on compact Go JSON representation, not raw input bytes.
- `records.align_channel_tick_grid_int` uses declared unique channels (≤32) and strictly increasing signed tick array, at most 4096 cells. Closed {channel,at,value} signed64 observations must have known unique channel/tick pair. Outputs tick-major/channel-minor cells with present bool and exact value or null. No imputation.
- `records.group_source_freshness_int` uses explicit unique keys and sources (≤32), cutoff and nonnegative max_age signed64; closed {key,source,at,value} rows (typed scalar null/bool/int64/string, serialized ≤4096 bytes), no duplicate key/source/tick, validates even future rows. Select latest at ≤ cutoff per declared key/source pair (≤4096); status fresh for age ≤ max_age, stale otherwise, absent if none. Age exact widened decimal string; ordinal points to original row; absent gives null at, age, value and ordinal. Caller cutoff is not proof of availability.
- `records.keyed_observation_value_ages_int` takes closed {key,at,value} scalar rows with strict per-key increasing tick in input order; per original ordinal returns previous_age (null on first), value_age (since last changed value including current row, "0" on first/change), changed (false first). Widened signed difference strings.
- `records.group_temporal_value_exposures_int` uses same validated observations, signed end strictly after every observation, positive signed max_age. Projects each supplied row to half-open interval ending at minimum of next same-key tick, explicit end, and widened at+max_age, preserving original ordinal/key/value. No extrapolation beyond max_age and no invented observations.

See [editable examples and independent oracle](../examples/data-transform-wave20/README.md). No real source retrieval, persistent state, scheduling or data availability guarantee.

### Keyset pages, ordinal postings and group patterns

Six pure bounded transforms, max 4096 records per table/output, 1 MiB combined input and result separately; invalid input or cancellation aborts without partial result. Identifier labels literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Typed scalars are null/bool/int64/string with 4096 serialized bytes maximum.

- `records.select_keyset_page` validates entire input strictly ascending and unique by 1–8 declared distinct key_fields and matching key_kinds (string or int64). String keys are literal identifier strings, integer keys exact signed64. Cursor empty starts from beginning, otherwise exact same tuple shape and exclusive lower bound (need not exist). Returns at most limit 1–4096 rows in input order, has_more, next_cursor last selected tuple only when more rows exist, otherwise null. No external cursor or snapshot guarantee.
- `records.build_scalar_postings` maps required scalar field to lists of original ordinals in first-value occurrence order (explicit null distinct from false/zero, absent refused).
- `records.query_posting_quorum` validates 1–32 strictly ascending unique ordinal lists, universe_count 0–4096, total references ≤32768; quorum 1..list count. Returns ascending original ordinals with support_count and zero-based supporting posting list ordinals, no duplicate counting within list.
- `records.match_grouped_scalar_patterns` matches exact contiguous 1–16 scalar pattern in each required string group occurrence sequence, all overlaps retained, returns key and original ordinals; order by first original ordinal. Group membership follows input order, not timestamps; missing value refused.
- `records.enumerate_group_windows` emits complete ordinal windows per group of width and stride 1–4096, starting at first observation of each group, output by first original ordinal. No partial window; 32768 total references max in both grouped window and pattern operations.
- `records.group_transition_matrix` counts adjacent scalar transitions within each group, including repeated self-transitions; returns sparse {key,from,to,count,outgoing_count} in first group then first transition order. Exact ratio count/outgoing_count is empirical observed transition frequency only, not a predictive model.

See [editable examples and independent oracle](../examples/data-transform-wave21/README.md). No external data retrieval, persistence or guarantee of ordering across different snapshots.

### Mergeable exact moments, frequency tables and indivisible group planning

Six pure operations, 4096 rows per input/output and separate 1 MiB combined input/result caps. Invalid input and cancellation abort without partial output; keys literal nonempty UTF-8 up to 256 bytes excluding U+FFFD.

- `records.build_group_moment_states_int` accepts closed {key,value} signed64 observations and emits group states {key,count,sum,sum_squares,min,max} in first group order. Sums and square sums are widened canonical decimal strings.
- `records.merge_group_moment_states_int` combines supplied partial states by key with exact arithmetic and extrema; count 1–1,000,000,000 per state and merged group, decimal strings ≤50 bytes, nonnegative squared sum. Checks necessary consistency (canonical integers, extrema/count/sum bounds, nonnegative variance, extrema contribution, constant-group exactness) but not mathematical realizability of every supplied state or partition disjointness.
- `records.finalize_group_moment_states_int` takes unique-key states and emits exact reduced rational mean and **population** variance, numerator and denominator decimal strings, count and extrema; no standard error or statistical inference.
- `records.merge_group_frequency_tables_int` takes closed {key,value,count} positive signed64 partial counts, typed scalar null/bool/int64/string value (serialized ≤4096 bytes), adds counts by exact pair in first pair occurrence order; signed64 overflow refused. Caller must establish nonoverlap of partial tables.
- `records.assign_cost_balanced_group_shards_int` accepts closed {key,cost} nonnegative signed64 caller costs, groups indivisible; sums widened, assigns groups in descending total cost (tie first occurrence) to least loaded of 1–32 shards (tie lowest ordinal). Emits group key, shard ordinal, cost and load_after as exact decimal strings, original source ordinals. Greedy deterministic LPT heuristic, not globally optimal or actual distributed execution.
- `records.plan_atomic_group_batches_int` uses same costs, positive signed64 capacity, next-fit groups in first occurrence order, group may not be split and over-capacity group refused. Emits batch ordinal, exact cost, keys and original row ordinals in group then within-group occurrence order. Not minimum batch count or a real capacity guarantee.

See [editable examples and independent oracle](../examples/data-transform-wave22/README.md). Supplied state and costs are not independently authenticated; these primitives do no persistence or worker dispatch.

### Parent-linked structured record forests

Six pure bounded operations on closed flat rows {id,parent,record}, where id is a unique literal nonempty UTF-8 string up to 256 bytes excluding U+FFFD, parent is another declared id or null for a root, and record is any decoded JSON object. No missing parents, duplicates, cycles or self-parenting. Maximum 4096 nodes, depth 16 (root depth zero), separate 1 MiB combined input/result caps; cancellation and malformed data abort without partial output. Roots and sibling order follow original flat input occurrence, even when children precede parents.

- `records.build_nested_record_forest` produces nested {id,ordinal,record,children} nodes with original zero-based ordinal, preserving payload. `records.flatten_nested_record_forest` reverses this representation; enforces unique IDs, canonical increasing sibling/root ordinals, complete 0..N−1 permutation, restores flat original order and derives parent from actual containment.
- `records.materialize_record_tree_paths` produces original ordinal/id/depth and root-to-node inclusive ID path in original input order.
- `records.aggregate_record_tree_subtotals_int` takes required exact signed64 amount_field on every payload, emits per node own-plus-descendant widened decimal subtotal and node_count in original order.
- `records.index_record_tree_preorder` emits original ordinal, id, depth, zero-based preorder number and exclusive subtree_end; all descendants including node occupy contiguous preorder span.
- `records.extract_record_tree_subforest` takes explicit distinct known roots (possibly interior nodes), rejects overlapping selections, returns selected nodes/descendants in original order, selected roots detached (parent null), other parents preserved. Empty selection yields empty forest.

See [editable examples and independent oracle](../examples/data-transform-wave23/README.md). No hierarchy is inferred from text or external data; input relationships are explicit and no records are persisted.

### Explicit ETL field contracts, exact conversions and sparse feature evidence

Six pure operations bound tables to 4096 rows, combined input/result separately to 1 MiB, cancellation and malformed contracts abort without partial data. Field identifiers are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD.

- `records.partition_by_field_contract` accepts unique closed field rules {field,kind,required,nullable} (≤64; 32768 row-rule cells). Kinds int64/bool/string/object/array/records; records means array of objects including empty, array accepts any array. Returns accepted and rejected arrays with original ordinal/row, rejected issues {field,code} in declared rule order, then sorted unknown fields when allow_extra=false. Codes missing/null/type/extra. Optional absence and explicit nullable null differ; all valid rows remain unmodified. Max 32768 issues.
- `records.parse_canonical_scalar_columns` uses unique closed {field,kind,nullable} rules (≤32, 32768 cells); kind int64 or bool. Fields required; accepts exact canonical signed64 decimal strings (no leading plus/zero, negative zero or whitespace) or literal "true"/"false", preserves explicit null only when nullable. Replaces selected fields on copied rows; one invalid value refuses whole result.
- `records.convert_affine_integer_fields` uses unique closed {field,numerator,offset,denominator} rules (≤32/32768 cells), signed64 inputs, nonzero numerator and positive denominator; computes (value*numerator+offset)/denominator in widened arithmetic, rejects noninteger result or signed64 overflow. Exact caller-defined transformation, no physical units inferred.
- `records.materialize_sparse_indicator_features` accepts 1–64 unique feature names and closed definitions {name,field,value}, exact typed scalar value (null/bool/int64/string; serialized ≤4096). Emits feature names in declared order and sparse rows {ordinal,true,missing} with ascending zero-based indexes; explicit null matches null, absence marked missing. Present known nonmatching value false. 32768 row-feature cells.
- `records.expand_sparse_indicator_features` takes the closed sparse representation with consecutive original ordinal, unique names and ascending disjoint true/missing indexes; emits dense {ordinal,values} feature map with true, false, or null for missing. Does not reconstruct source fields.
- `records.match_compound_reference_ordinals` takes parents/children and distinct ordered fields for each side of equal arity 1–8; each key cell required typed scalar, explicit null is ordinary exact key value. Duplicate parent tuple refused even unreferenced, returns every original child ordinal with matching parent ordinal or null. No fuzzy or inferred foreign key identity.

See [editable examples and independent oracle](../examples/data-transform-wave24/README.md). No source retrieval, data mutations outside returned copies or inference of validity beyond declared rules.

### Explicit research features, reference ranks and paired observations

Six pure operations, 4096 rows per input/output and separate 1 MiB combined input/result caps; invalid inputs/cancellation abort without partial data. Field and model/group labels are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Numeric observations and coefficients are exact signed int64.

- `records.score_explicit_linear_models_int` takes 1–16 unique closed {name,intercept,terms} models, 1–32 distinct {field,coefficient} terms each. Scores each row by supplied intercept plus weighted values in widened arithmetic, returns ordinal, model and exact decimal score in row/model order; 32768 row-term cells and 4096 row-model results. No fitting/model validity or decision.
- `records.match_weighted_numeric_neighbors_int` uses 1–16 unique closed {field,weight} definitions with positive signed64 weights, required int64 values on both tables. For every left row ranks right candidates by exact sum weight*(left−right)^2 (decimal string), ties original right ordinal; emits up to limit 1–32, zero-based rank, both original ordinals. Reuses right rows, no matching identity claim. 1,048,576 pair-field work maximum.
- `records.fit_empirical_cdf_table_int` fits a saved reference table from nonempty exact int64 column; returns total and ascending distinct {value,count} bins. `records.apply_empirical_cdf_table_int` accepts a closed reference with total 1–1,000,000,000 and up to 4096 strictly increasing signed bins, positive counts summing to total; returns each query original ordinal and exact less/equal/total counts. No fitting on query rows; caller responsible for reference suitability and leakage.
- `records.materialize_pairwise_complete_samples_int` takes explicit 1–32 distinct ordered field pairs {left_field,right_field}, different names; emits per pair original ordinal,left,right samples only when both present int64, plus excluded_count. Missing/null excluded, other wrong types refused even if counterpart missing, 32768 row-pair cells. No imputation.
- `records.build_group_cross_moment_states_int` takes closed {key,left,right} signed pairs, emits group count, exact widened sum_left,sum_right,sum_left_squares,sum_right_squares,sum_cross decimal strings in first group order. These are sufficient-statistic components, not regression, independence or inference.

See [editable examples and independent oracle](../examples/data-transform-wave25/README.md). No external market/data access, future accuracy, profit, or statistical significance claims.

### Saved registry presence, cohorts and ranked-list order edits

Six pure transforms bound each array/table to 4096 entries and combined input/result separately to 1 MiB. Invalid data or cancellation aborts without partial result. Keys literal nonempty UTF-8 up to 256 bytes excluding U+FFFD.

- `records.materialize_snapshot_presence_int` accepts nonempty ordered unique key roster, snapshots closed {at,complete} strictly increasing signed64 ticks, observed unique closed {key,at} known pairs. Produces rectangular tick-major/key-minor matrix (≤4096 cells). Observed keys present regardless of completeness; unobserved are absent only at caller-declared complete tick, otherwise unknown. No inferred sale or coverage proof.
- `records.extract_presence_spell_windows_int` accepts the exact rectangular matrix and declared same keys/ticks, signed horizon end > final tick. Emits consecutive present runs per key (roster then tick order), start first observed tick, end first following nonpresent tick or horizon, count and boundary absent/unknown/horizon. These are observation-window summaries, not claims of continuous actual presence.
- `records.count_snapshot_presence_transitions_int` uses same matrix, compares adjacent ticks; gained absent→present, lost present→absent, retained present→present, absent absent→absent; unknown counts any pair with unknown and is excluded from known transition counts.
- `records.build_observed_presence_cohorts_int` assigns each key to first observed present tick (never-observed excluded); emits cohort/tick pairs with original cohort size, observed present/absent/unknown counts for each later tick, no implicit missing-as-absent. First observed is not necessarily first actual appearance.
- `records.align_ranked_list_positions` takes unique string lists before/after, outputs before-order existing/removed then after-order added, zero-based before/after ordinals or null, status unchanged/moved/removed/added, bounded output.
- `records.plan_keyed_rank_reorder` requires same unique set, computes one deterministic longest increasing subsequence of original positions in target order (minimal terminal original position per length), keeps those keys in order and emits actual single-item moves for others, processing target from right to left. Each move has key, from index before removal, to index after removal. Applying in returned order reconstructs target; number of moves n−LIS is minimal for single-item relocation. No persistence or API effects.

See [editable examples and independent oracle](../examples/data-transform-wave26/README.md). All counts are descriptive of supplied snapshots only.

### Explicit entity-linkage evidence and partition continuity

Six pure bounded operations: up to 4096 input/output rows per table and 1 MiB combined input/result separately. Labels are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD; scalar values exact null/bool/int64/string, serialized ≤4096 bytes. Invalid data/cancellation abort without partial result.

- `records.generate_compound_block_candidates` takes 1–8 unique closed blocking passes {name,left_fields,right_fields} with equal arity 1–8 and unique field names on each side. Uses exact typed tuple equality, missing/null makes a row ineligible for that pass (other present values still validated). Emits unique left/right ordinal pairs sorted by ordinals with matching pass names in declared order; ≤32768 pair-pass witnesses. Blocking is not identity evidence.
- `records.score_candidate_field_evidence_int` takes unique closed supplied {left_ordinal,right_ordinal} pairs and 1–16 distinct ordered rules {left_field,right_field,match_weight,mismatch_weight}, signed64 weights. Required compared fields when present must be scalar; missing/null incomparable and score zero. Exact match vs mismatch counts and widened decimal score for each supplied pair in order, 32768 pair-rule cells. No probability interpretation.
- `records.resolve_constrained_entity_links` takes unique node IDs with explicit source, undirected edges {left,right,score}, cannot_link {left,right}, all known distinct endpoints, no duplicate undirected pair in each list. Greedy processing descending signed score then original edge ordinal, merging components only if no forbidden cross-pair and no duplicate source in resulting component. Decisions in processing order: accepted, already_linked, cannot_link, source_conflict (veto has precedence). Components output in first node order, entity label first member ID, members original node order. 1,048,576 membership/veto checks. No claim of optimal clustering or identity.
- `records.compare_entity_partitions` takes closed {entity,members} rows, unique nonempty member sets partition identical supplied member universe (≤4096), unique entity labels. Emits nonzero intersections in before/after row order with overlap and sizes; unchanged when one-to-one membership, split when only old group overlaps multiple, merge when only new does, complex when both. Labels alone do not imply continuity.
- `records.assign_entity_continuity_labels` uses same partitions and min_overlap 1–4096, carries previous entity label only for reciprocal unique largest intersection meeting threshold; tie or nonreciprocal yields null, best_overlap always observed max. Output after order. No identities assigned automatically outside returned proposal.
- `records.materialize_entity_field_evidence` joins explicit partition members against exact matching unique ID roster in supplied rows, 1–16 declared fields, ≤32768 row-field cells/4096 entity-field cells. Outputs each entity/field with distinct typed values and original row ordinals (member order), missing ordinals separate; explicit null is a known value. No field value selected or inferred.

See [editable examples and independent oracle](../examples/data-transform-wave27/README.md). All operations process supplied evidence, never access sources or assert actual entity identity.

### Explicit temporal membership, priority overlays and state-machine events

Six pure transforms, max 4096 input/output rows and separate 1 MiB combined input/result caps. Invalid data/cancellation abort without partial output. Identifiers literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Interval rows are closed {key,start,end} with exact signed64 nonempty half-open boundaries, plus explicitly described extra field where applicable.

- `records.sweep_keyed_interval_memberships_int` produces nonempty active slices for every consecutive distinct endpoint pair, key then time order; ordinals are sorted original interval positions. Gaps with no active rows omitted; touching endpoints switch membership exactly. Maximum 32768 active ordinal references.
- `records.overlay_keyed_interval_priorities_int` uses extra signed64 priority per interval; same slices and active cap, highest priority wins only when unique. Outputs winner_ordinal null on tie, priority and top_count even on ties. No implicit conflict resolution.
- `records.full_join_keyed_interval_timelines_int` requires each side internally nonoverlapping per key (touching allowed), then emits all nonempty union slices with left/right original ordinal or null; no nearest carry or slices with both absent.
- `records.match_keyed_timed_event_patterns_int` takes closed {key,at,token} observations nondecreasing tick per key (ties preserve original order), explicit token pattern 1–8, nonnegative max_gap and max_span signed64. Returns first lexicographic complete increasing ordinal subsequence for each matching start, with every successive tick gap and total span within bounds (inclusive). Not a greedy partial match; overlapping starts allowed. 1,048,576 search checks max, complete refusal on exhaustion.
- `records.group_time_weighted_categories_int` adds typed scalar value (null/bool/int64/string; serialized ≤4096 bytes) to intervals, requires no same-key overlaps, sums exact widened durations by key/value, emits decimal duration and interval_count in first pair occurrence order. Gaps contribute nothing.
- `records.fold_grouped_state_machine` takes closed {key,event} and unique closed transition rows {state,event,next}, explicit initial state per group. Folds in original input order, emits ordinal/key/before/after/changed, missing transition refuses whole result. No external execution or automatic state persistence.

See [editable examples and independent oracle](../examples/data-transform-wave28/README.md). All boundaries, priorities and transition rules come from supplied data, not inferred truth, future availability or actual scheduling.

### Nested record normalization and collection transforms

Six pure operations, max 4096 table rows/output entries and separate 1 MiB combined input/result caps. Invalid inputs/cancellation abort without partial output. Names/path segments are literal nonempty UTF-8 up to 256 bytes excluding U+FFFD. Scalars exact null/bool/int64/string, serialized ≤4096 bytes.

- `records.extract_nested_object_columns` takes 1–32 unique closed {name,path} definitions, literal object-key segments 1–8 deep, no duplicate or ancestor/descendant path overlap (no array traversal). Removes selected leaves from copied residual objects, preserves empty ancestor objects, emits closed {columns,rows} with each row {residual,cells} containing ordered {present,value} cells. Missing intermediate is absent, explicit non-object intermediate refuses; explicit null leaf distinct from absent. 32768 row-column cells.
- `records.restore_nested_object_columns` restores exact decoded original objects from valid canonical representation, forbids residual leaf collisions or inventing missing ancestor objects, absent cell must have null value. Does not preserve raw lexical JSON.
- `records.partition_scalar_collections` uses named array field (≤256 scalars), unique scalar needles ≤256 and mode any/all/none (empty needles: false/true/true respectively for known arrays); duplicate elements don't affect membership. Returns matched/unmatched/unknown original ordinal+row arrays, unknown reason missing or null, all present items validated.
- `records.group_array_category_counts` groups by required string group field, exact scalar array items, includes duplicates in occurrences and deduplicates per original row for row_count. Required array ≤256, ≤32768 total items, output first group/value occurrence order.
- `records.align_nested_child_arrays` takes two distinct named child record array fields (≤256 records each per parent) and ordered unique key field lists of equal arity 1–8. Exact typed scalar tuples including null, missing key refused, duplicate tuple within either child table refused. Full outer alignment in original parent then left child order, followed by right-only children, emits parent_ordinal, left/right child ordinal and records (null absent).
- `records.flatten_rectangular_tensor_field_int` explicit shape 1–4 positive integer axes, ≤4096 cells each, ≤32768 overall. Requires exact nested array sizes and signed64 leaves at declared depth; emits original ordinal and row-major flattened values, no padding or type coercion.

See [editable examples and independent oracle](../examples/data-transform-wave29/README.md). No external source retrieval or persistence.

### Exact itemset patterns, containment and observed association

Six pure collection transforms for supplied saved transactions. Tables and result rows ≤4096 and combined input/result separately ≤1 MiB. Transactions are closed {items} rows, each a unique string set of up to 64 labels (empty allowed, total ≤32768 references). Labels literal nonempty UTF-8 ≤256 bytes excluding U+FFFD. Invalid input/cancellation refuses whole result.

- `records.enumerate_frequent_itemsets_int` enumerates distinct nonempty itemsets up to explicit max_size 1–3, returns items sorted literal and support count for support ≥ positive min_support, sorted by size then lexicographic tuple. Work ≤1,048,576 generated combinations, ≤32768 distinct intermediate patterns, ≤4096 results; no silent truncation.
- `records.evaluate_itemset_association_rules_int` takes ≤128 unique explicit ordered rules {antecedent,consequent}, nonempty disjoint unique sets ≤16 each, nonempty corpus, ≤1,048,576 transaction-rule item checks. Returns ordinal, antecedent/consequent/joint counts and total, exact reduced rational support, confidence and lift as {numerator,denominator} decimal strings; undefined ratio null. Descriptive, not statistically significant or causal.
- `records.build_itemset_inclusion_edges` takes ≤64 named closed {name,items} sets, unique names and distinct set memberships, computes immediate proper-subset edges (no declared intermediate strict subset), emits subset/superset names and ordinals by original subset then superset order. Empty set allowed; identical memberships refused to preserve partial order.
- `records.select_diverse_itemset_coverage_int` takes candidate transactions and unique explicit closed {item,weight} positive signed64 item weights; unknown items refused, unused weights allowed. Greedily selects up to count limit 1–128 by greatest new weighted coverage, tie lowest original ordinal, stops at zero gain. Emits ordinal, exact widened marginal_weight string, sorted new_items and covered_count. ≤1,048,576 membership work. Not global maximum coverage or evidence of diversity beyond supplied items.
- `records.compute_itemset_closures` takes ≤128 distinct query sets ≤16 items, including empty; computes support and sorted intersection of supporting transactions, null closure if zero support. No fabricated transaction.
- `records.compare_itemset_support_int` uses two nonempty supplied corpora and same query format, outputs exact left/right counts/totals and signed reduced rational right proportion minus left. Closure/contrast work bounded at 1,048,576 checks, no significance or forecast.

See [editable examples and independent oracle](../examples/data-transform-wave30/README.md).

### Canonical labeled sparse integer matrices

Six pure structured numeric table operations. Canonical sparse object is {rows,columns,cells}: ordered unique literal UTF-8 label arrays (up to 4096 each, nonempty labels ≤256 bytes excluding U+FFFD; label arrays may be empty) and ≤4096 closed {row,column,value} cells, zero-based coordinates in strict row-major order, nonzero canonical signed decimal strings of ≤80 digits. Unlisted cells zero. No duplicate coordinates; separate 1 MiB combined input/result caps; invalid input and cancellation refuse whole output.

- `records.build_labeled_sparse_matrix_int` accepts ordered row/column labels and closed {row,column,value} entries using labels and signed64 integer values, validates unique known coordinates including zero entries, omits zero, returns canonical sparse object.
- `records.materialize_labeled_sparse_matrix_int` returns closed {rows,columns,values} dense row-major decimal-string arrays including zero, max 4096 dense cells.
- `records.add_labeled_sparse_matrices_int` requires identical ordered row/column rosters, exact addition with zero cancellation and canonical output. `records.multiply_labeled_sparse_matrices_int` requires ordered left columns equal right rows, exact sparse matrix product, left row/right column rosters; ≤1,048,576 nonzero multiply-adds and 32768 intermediate coordinates. Final nonzero values exceeding 80 digits or >4096 results refused, no truncation.
- `records.slice_labeled_sparse_matrix_int` takes explicit unique known label subsets in arbitrary desired order, remaps coordinates.
- `records.merge_labeled_sparse_matrix_tiles_int` takes ≤32 canonical sparse tile objects and explicit output label rosters, requires all tile labels known, remaps nonzero coordinates; any duplicate nonzero coordinate refused (implicit zero is no evidence). No dependence on tile order for valid canonical output.

See [editable examples and independent dense oracle](../examples/data-transform-wave31/README.md). These operations represent and manipulate supplied numeric tables only; no external file or matrix library dependency, approximate arithmetic, model training or execution.

### Grouping sets, mergeable distinct values and exact grouped histograms

Six pure bounded operations. Max 4096 rows per table/output and separate 1 MiB combined input/result caps; invalid inputs and cancellation refuse the whole result. Labels literal nonempty UTF-8 ≤256 bytes excluding U+FFFD; scalars exact null/bool/int64/string, serialized ≤4096 bytes.

- `records.rollup_grouping_sets_int` accepts 1–16 unique ordered grouping lists, each 0–8 distinct named fields, required typed scalar fields and exact signed64 measure. Emits fields, tuple key, count and widened decimal sum in grouping declaration then first tuple encounter order. An empty grouping is a grand total (count zero and sum "0" on empty input); actual null category remains tuple [null], not grand total. ≤32768 row-field/grouping cells. No implicit rollup rules.
- `records.group_ratio_of_sums_int` takes closed {key,numerator,denominator} exact signed64 values with nonnegative denominators, emits per-group count, numerator_sum and denominator_sum widened decimal strings, exact reduced rational ratio or null if total denominator zero. Ratio of sums is not unweighted average of row ratios.
- `records.merge_group_distinct_states` takes closed {key,values} partial arrays of up to 4096 distinct typed scalars per state; union across repeated groups in first group/value encounter order, preserves same closed shape. ≤32768 total references and ≤4096 values per merged group. No double-counted categories or approximate sketch.
- `records.build_group_histogram_states_int` takes closed {key,value} signed64 observations and ≤64 explicit strictly increasing signed64 edges (empty allowed). Output closed {edges,states}, each state {key,counts,total}; counts correspond to below first edge, each half-open bin [edge_i,edge_(i+1)), and ≥last edge. Empty edges one unbounded bin. Groups first observed order.
- `records.merge_group_histogram_states_int` merges 1–32 supplied tables with identical edges, unique keys per table and exact nonnegative signed64 counts/total consistency; overflow refused, preserves first group order. Caller responsible for disjointness, no authentication.
- `records.coarsen_group_histogram_states_int` accepts strictly increasing subset of old edges (possibly empty), exactly sums aligned fine bins including tails, no interpolation or invented distribution. Histograms capped at 32768 state-bin cells.

See [editable examples and independent oracle](../examples/data-transform-wave32/README.md). No persistence, worker dispatch, statistical inference or source verification.

### Reversible numeric representations and exact row constraints

- `records.encode_grouped_integer_deltas_int(rows)` accepts closed `{key,value}` rows with nonempty literal bounded key and signed64 value, produces `{key,delta}` in original order. Per-key first delta is from zero, later delta is from previous value of same literal key. Decimal strings are exact widened signed arithmetic; no sorting or time assumption. `decode_grouped_integer_deltas_int(rows)` reconstructs original rows, refusing noncanonical decimal encodings or any intermediate signed64 overflow. Both permit empty arrays.
- `records.pack_integer_reference_blocks_int(values,block_size)` divides signed64 values into consecutive blocks (size 1–1024, final may be shorter), output closed `{base,offsets}` rows where base is signed minimum and offsets canonical nonnegative exact decimal strings. `unpack_integer_reference_blocks_int(blocks)` validates each nonempty block, at least one zero offset, length and signed64 reconstruction before returning values in original order. No byte compression ratio or external storage claim.
- `records.classify_interval_pairs_int(pairs)` accepts closed signed64 left_start/left_end/right_start/right_end records, both intervals nonempty half-open. Emits zero-based ordinal and one of before, meets, overlaps, starts, during, finishes, equal, finished_by, contains, started_by, overlapped_by, met_by, after. Touching endpoints do not overlap. Exact comparison, no subtraction or temporal availability inference.
- `records.partition_integer_field_constraints(rows,rules)` accepts 1–32 closed `{left,right,op}` rules (literal field names, lt/le/eq/ne/ge/gt); all touched fields must exist and be signed64 even on rejected rows. All rules are evaluated in original order. Returns `accepted` original rows and `rejected` records containing original zero-based ordinal, unchanged row and zero-based failed rule ordinals. Empty data permitted. Extra data fields are preserved. No automatic domain validation.
- All operations are pure, bounded to 4096 rows/values, 1 MiB serialized input and output, and cancellation without partial return. Constraint work is capped at 32,768 row×rule checks. Literal identifiers follow the common record helper (nonempty ≤256 bytes, valid UTF8, no U+FFFD).

### Supplied keyed linear reference curves

All six pure operations accept explicit closed `{key,x,y}` knots with literal nonempty key and signed64 integer x/y. Each key must have at least two knots, in strictly increasing x order within the original input (keys may interleave). Empty curve input is valid only if there are no queries needing a curve. No extrapolation. Rational results are reduced decimal-string numerator and positive denominator. Exact arithmetic does not narrow differences at signed extremes.

- `records.evaluate_keyed_linear_curves_int(knots,queries)`: closed `{key,x}` queries, inclusive endpoint interpolation; returns ordinal, key and rational value.
- `records.invert_monotone_keyed_linear_curves_int(knots,queries)`: closed `{key,y}` queries, each supplied curve must be strictly monotone increasing or decreasing in y, even unqueried. Returns rational x as value, ordinal, key.
- `records.keyed_linear_curve_slopes_int(knots)`: outputs each adjacent segment as key,start,end,and exact rational slope, in first-appearance key order and ascending x.
- `records.integrate_keyed_linear_curves_int(knots,windows)`: closed `{key,start,end}` signed64 windows with start<end, contained in curve's inclusive domain. Exact signed area via trapezoids between supplied breakpoints; returns ordinal,key,integral.
- `records.keyed_linear_curve_window_extrema_int(knots,windows)`: same windows, returns minimum,maximum rational values plus earliest original signed coordinate for each extreme (minimum_at,maximum_at), ordinal,key. Ties and flat portions select earliest point.
- `records.compare_keyed_linear_curves_int(left,right,windows)`: same windows must be inside both curves for each queried key, returns max_abs_difference exact rational and earliest coordinate at, ordinal,key, using union of breakpoints. Unqueried valid keys may differ.

Each records input ≤4096 rows, literal identifiers ≤256 UTF8 bytes with no U+FFFD, serialized input/output ≤1MiB, aggregate window work ≤32768 traversed knot counts, cancellation without partial output. Curves and windows are caller supplied; analysis does not infer measurement accuracy, temporal availability, predictive validity or future performance.

### Closed numeric uncertainty bounds

These operations process explicit caller-supplied inclusive lower/upper signed64 intervals (not temporal half-open intervals), including point intervals. They assume no probabilities, provenance, accuracy, independence in real observations or future outcomes. Group comparisons and interval arithmetic describe possible values in the Cartesian product of supplied bounds; correlated constraints not represented.

- `records.reconcile_numeric_bounds_by_key_int(rows)`: closed `{key,lower,upper}` rows, ordered by first key appearance. Returns key,count,status consistent/conflict, intersection (closed bounds or null if empty), largest_lower,smallest_upper and envelope covering all provided ranges. Distinguishes conflicting bounds from inferred truth and retains conflict evidence; does not mutate input.
- `records.classify_interval_thresholds_int(rows,thresholds)`: same rows, 0–64 strictly increasing signed64 thresholds. Bin ordinal counts cuts ≤ value, so an exact cut belongs to the upper bin. Emits ordinal,key,first_bin,last_bin (inclusive possible range) and definite when identical. No invented probability between bins.
- `records.group_interval_rank_bounds_int(rows)`: original ordinal,key,best_rank,worst_rank (one-based descending competition rank counting strictly greater peers, equal values share rank); each row independently takes any value inside bounds. Best counts competitors whose lower exceeds own upper, worst counts competitors whose upper exceeds own lower. No simultaneous attainment guarantee across rows.
- `records.group_interval_dominance_pairs_int(rows)`: ordered distinct same-key original row ordinals (left then right), emits only possible strict greater pairs; definite is true iff left lower exceeds right upper. Duplicate rows distinct. Does not infer causality.
- `records.multiply_interval_bounds_int(pairs)`: closed `{left_lower,left_upper,right_lower,right_upper}` pairs, outputs original ordinal and exact widened decimal-string lower,upper of four corner products. `records.divide_interval_bounds_int(pairs)` similarly returns reduced rational lower,upper with positive denominator, but fully refuses any divisor interval containing zero.
- All support empty arrays, ≤4096 records per input, 1 MiB serialized input/output caps, literal keys ≤256 UTF8 bytes and no U+FFFD. Pairwise comparisons bounded by 1,048,576 sum of squared group sizes and dominance output ≤4096 rows; cancellations and errors return no partial output.

### Empirical relational design and symbolic functional dependencies

- `records.discover_minimal_keys(rows,fields)` searches nonempty subsets of 1–8 distinct declared literal fields, requiring nonempty input. A key distinguishes every original row, even exact duplicate rows (duplicates can make every candidate fail). Returns all inclusion-minimal valid field lists, ordered by increasing cardinality then ascending bitmask of original field order. No database uniqueness or future guarantee.
- `records.discover_minimal_determinants(rows,fields,target)` searches the same candidates, also empty subset, where equal typed determinant tuples always have equal target scalar. Target must not appear among candidate fields. A constant target yields empty determinant. Original duplicate rows are accepted. Output and ordering as for keys.
- `records.audit_tuple_inclusion(left,right,left_fields,right_fields)` checks equal arity (1–8), emits one record per distinct left tuple in first appearance order: tuple,left_count,right_count,included. Right duplicates not collapsed for multiplicity; absent right tuple has zero count. Only left-domain inclusion is assessed.
- `records.decompose_binary_relation(rows,left_fields,right_fields)` projects to two distinct relation tables, each field list 1–8 (union may be 16), preserving first occurrence. Computes natural join cardinality without materializing join using projection counts on shared tuple. Empty shared field set means Cartesian join. Output left,right,source_distinct_count,join_distinct_count,spurious_count,lossless; compares distinct projected source on union of declared fields, not unselected extras or row multiplicity. All original projected tuples are retained by joining, so equality of cardinalities proves losslessness for supplied finite projected relation.
- `records.compute_attribute_closure(fields,rules,seed)` uses closed singleton-RHS `{lhs:[fields],rhs:field}` rules (lhs may be empty, all fields declared), returns closure of supplied seed (may be empty), ordered by declared fields. Refuses duplicate rules regardless of LHS order. Symbolic implication under declared functional dependencies, not observed evidence.
- `records.minimize_functional_dependency_cover(fields,rules)` reduces extraneous LHS attributes in original rule and declared field order, then removes redundant rules in surviving original order, yielding equivalent singleton-RHS irredundant cover. Not necessarily globally smallest or unique; rule list may be empty.

Typed row equality supports JSON null, bool, signed64, string; no missing fields (all referenced fields required), no arrays/objects as tuple components; exact typed JSON value equality with literal string, not collation. Unreferenced data fields ignored. Names ≤256 UTF8 bytes, no U+FFFD; scalar serialized ≤4096 bytes, each records input ≤4096, aggregate serialized input/output ≤1MiB. Subset search capped at 65,536 rows×candidate-mask count; symbolic 8 declared fields/64 rules. Cancellation and refusal return no partial result. These formulas do not infer that an observed dependency is a valid business rule or that supplied symbolic rules are true.

### Observed categorical sequence mining and prefix counts

Inputs `sequences` are closed `{key,values}` records with unique nonempty literal keys and ordered arrays of scalar null/bool/signed64/string tokens; no array/object tokens. Empty sequences and empty collection accepted. Typed literal equality, no token coercion or normalization.

- `records.discover_group_ngrams(sequences,width)`: fixed width 2–8, enumerates contiguous windows (overlaps count); each distinct token sequence has values,occurrences, support (# distinct supplied sequences containing it), in first occurrence order.
- `records.discover_group_precedence_pairs(sequences,max_distance)`: ordered pairs of tokens at distinct source positions with positive ordinal distance ≤1–64 supplied bound. Counts every qualifying pair, including repeated values; output as ngrams, first occurrence order by sequence, left then right position.
- `records.locate_disjoint_group_patterns(sequences,pattern)`: nonempty pattern ≤8; earliest matching start then resume after full pattern, maximum number of disjoint matches of equal fixed width. Returns key,start,end (zero-based half-open local position; different sequences not joined).
- `records.profile_group_context_continuations(sequences,pattern)`: all overlapping pattern matches, total occurrences, support (# sequences), terminal (# matched at sequence end), continuations list of distinct immediate next tokens and count (first observed order). Null token distinct from terminal; counts only, not a prediction.
- `records.build_sequence_prefix_trie(sequences)`: flat observed prefix rows `{prefix,count,terminal}`, root empty array first and all distinct prefixes in first encounter order. count includes every sequence sharing prefix, terminal counts exact sequences including duplicates under different keys. Root count 0 for empty corpus, root terminal counts empty sequences.
- `records.match_sequence_prefix_trie(trie,queries)`: closed prefix rows with unique typed prefix, root required, every non-root parent required, count=terminal+sum immediate child counts, positive non-root counts and ≤4096 any count. Queries are arrays of token arrays. Returns ordinal,matched_length (longest observed prefix),prefix_count and exact_terminal_count (0 when unmatched suffix). Empty prefix counted using the root.

Caps: ≤4096 sequences/records/queries, sequence/query/prefix ≤64 tokens, total source tokens and total query tokens each ≤4096; token JSON bytes ≤1024; ngram/pair work ≤32768 matches, ≤4096 distinct mining keys and trie nodes, aggregate stored serialized keys ≤1MiB; input/output JSON ≤1MiB. Literal key ≤256 UTF8 bytes no U+FFFD. All cancellation/errors refuse without partial result. These are descriptive transformations of supplied observations, not evidence of temporal causality or future behavior.

### Keyed two-axis coverage rectangles

Closed `{key,x0,x1,y0,y1}` signed64 rectangles, strictly x0<x1 and y0<y1, half-open on both axes. No physical units, timing or geography inferred; could model arbitrary two-dimensional validity/evidence scopes. Literal key ≤256 UTF8 bytes, no U+FFFD. Duplicate source rectangles are distinct. All original ordinals zero-based.

- `records.match_keyed_rectangle_points_int(rectangles,points)`: closed `{key,x,y}` points; output original ordinal,key,matches (all containing same-key original rectangle ordinals in source order), status matched/gap/unknown_key. Touching upper faces excluded.
- `records.intersect_keyed_rectangles_int(left,right)`: one nonempty clipped overlap for each same-key pair, emits rectangle bounds plus left_ordinal/right_ordinal in original nested left/right order. Edge touching isn't overlap.
- `records.subtract_keyed_rectangles_int(subjects,cutters)`: each subject independently minus union of same-key cutters, first clip cutters to subject then partition along all boundaries. Outputs nonoverlapping retained rectangle cells within each subject, plus subject_ordinal. Different subjects may overlap; no coalescing adjacent pieces. Subject order, then ascending x/y coordinates.
- `records.materialize_keyed_rectangle_cells_int(rectangles)`: each key in first appearance order, partition at all its x/y boundaries, omit uncovered cells; each rectangle result includes members (original containing ordinals). Nonoverlapping cells within a key, ascending x then y. No merging.
- `records.group_rectangle_depth_area_int(rectangles)`: same arrangement; per key emits depths list of positive multiplicities and exact decimal widened areas for that depth, ascending depth (no outside depth zero). Overlapping duplicate rectangles increase depth.
- `records.compare_keyed_rectangle_coverage_int(left,right)`: per key observed in left then right order, exact decimal widened left_only,right_only,both area, based on each side's union. Duplicate rectangles on one side do not double count.

Each rectangle input ≤128, points ≤4096, output rows ≤4096, aggregate membership ordinals ≤32768, aggregate arrangement work ≤1,048,576 cell×rectangle tests, serialized input and output ≤1MiB. Exact comparisons and widened area products handle full signed64 domain; empty inputs accepted. Cancellation and refusal no partial output. These are computations over explicitly supplied rectangles, not evidence of actual spatial coverage, timestamp availability or source validity.

### Explicit weighted ranking evidence

All use a caller-declared ordered array of 1–64 unique literal candidate identifiers. Each ranking is a complete strict permutation (no ties, unknown or missing candidates); weighted inputs are 1–256 closed `{ranking:[...],weight:int64}` rows with strictly positive weight. Duplicate rankings allowed. No inferred preference or real-world decision authority.

- `records.build_pairwise_preference_counts_int(candidates,rankings)` emits one unordered candidate pair in declaration order, left,right,left_preferred,right_preferred exact widened decimal weight sums.
- `records.aggregate_ranked_preference_scores_int(candidates,rankings,scores)` accepts nonnegative nonincreasing signed64 positional score vector matching candidate count; returns candidate, exact decimal weighted score in declared order, not ranked selection.
- `records.compute_preference_strong_paths_int(candidates,rankings)` constructs edges only for strict pairwise preference, edge strength is total preference weight in winning direction, path strength weakest edge. Returns each pair left,right,left_to_right,right_to_left strongest path weights (zero if none). No winner selected.
- `records.aggregate_ranked_preference_elimination_int(candidates,rankings)` explicit iterative weighted highest-active ranking totals. Strict >half total stops with majority and winner identifier; otherwise remove unique minimum-weight active candidate, or stop with tie and winner null if minimum tied. Returns rounds of counts (candidate,exact decimal weight) plus eliminated identifier or null. No tie-breaking randomness and no external action.
- `records.compute_preference_majority_components_int(candidates,rankings)` strongly connected components of strict pair preference directed graph; returns members in declared order, components in first member declaration order, and number of distinct other components with direct incoming edge. Cycles and disconnected ties remain evidence, not ranked output.
- `records.compute_ranked_preference_pairwise_agreement_int(candidates,pairs)` input ≤256 closed `{left:[...],right:[...]}` strict complete unweighted rankings; returns original ordinal, agreeing_pairs, disagreeing_pairs of candidate order. Empty pairs accepted.

Literal identifiers nonempty ≤256 UTF8 bytes without U+FFFD, input/output JSON ≤1MiB, bounded quadratic ranking pair scoring and cubic path analysis on ≤64 candidates, cancellation/refusal no partial output. Exact signed64 weights multiplied and summed with widened arithmetic. Descriptive research on supplied preferences; no claim of optimality, actual popularity, decision validity or future outcomes.

### Explicit discrete multi-resource capacity planning

Slots are closed unique `{resource,tick,capacity}` rows: literal resource name, signed64 integer tick and nonnegative signed64 capacity units. Tick values are discrete, not wall-clock, no implicit capacity for missing cells. Uses are closed `{resource,tick,amount}` positive signed64 amount. Needs are closed `{resource,amount}` rows (1–16 unique resource names). All identifiers nonempty ≤256 UTF8 bytes without U+FFFD.

- `records.build_resource_tick_slack_int(slots,uses)`: sum uses (duplicate cells supported), emit known slots in original order then unknown used cells in first appearance order with resource,tick,capacity (null if unknown), used exact decimal widened sum, slack exact decimal capacity minus used (null if unknown), status within/over/unknown. Unknown doesn't imply zero usage.
- `records.find_joint_resource_tick_windows_int(slots,needs)`: maximal consecutive discrete ticks where every requirement has sufficient explicit capacity. Returns ascending inclusive start/end and count; gaps or missing cells split windows, no enumeration outside supplied ticks or endpoint overflow.
- `records.plan_ordered_resource_tick_requests_int(slots,requests)`: closed unique-id `{id,earliest,latest,duration,needs}` requests in original priority order. Inclusive earliest/latest ticks for complete execution, duration 1–4096 consecutive ticks; earliest feasible run satisfying all resource needs per tick, subtract from private model only if entirely placeable. Emits id,status placed/unplaced,start/end (inclusive or null). Greedy, not global optimum.
- `records.plan_divisible_resource_tick_work_int(slots,requests)`: closed unique-id `{id,resource,earliest,latest,amount,max_per_tick}`, positive total amount/rate, fills earliest explicit ticks up to available and max_per_tick. All-or-none model: insufficient total leaves capacity intact and parts empty. Emits id,status,parts list of tick/amount; gaps allowed.
- `records.admit_resource_tick_bundles_int(slots,bundles)`: closed unique-id `{id,uses}` with nonempty distinct resource/tick uses per bundle. Process input priority order, accept and subtract all model cells only if each use fits; missing slots insufficient. Emits id,accepted,insufficient_uses zero-based original use ordinals. Refuses malformed duplicates.
- `records.allocate_max_min_integer_fair_int(capacity,requests)`: single nonnegative signed64 capacity, closed unique-id `{id,demand}` nonnegative signed64 demands. Exact integer max-min level, allocate min(demand,level), then single units to still unsatisfied in input order until remaining exhausted. Returns id,allocated,unfilled; surplus left unused when all satisfied. No overflow or per-unit loops.

Each input records ≤4096; planners/bundles ≤128 requests, model bundle aggregate ≤32768 uses and divisible output ≤4096 parts; joint/rigid checks ≤1048576 resource-cell tests; all JSON input/output ≤1MiB. Missing modeled capacity never treated as available, refusal/cancel no partial output. These are pure simulations and evidence over supplied data, not actual reservations, job dispatch or external actions; no outcome, fairness beyond specified discrete rule or optimum guarantee.

### Exact poststratification and weighted descriptive analysis

Target rows are closed `{stratum,population}` with 1–128 distinct literal strata and positive signed64 population; sample stratum always must be declared. Rational values use reduced decimal-string numerator and positive denominator; sums/products widened. Explicit supplied weights, not statistically inferred.

- `records.build_poststratification_weights_int(sample,target)`: sample closed `{stratum}` rows, duplicates count as observations. Per target order stratum,population,sample_count,weight=population/count exact rational, status covered/uncovered and null weight if uncovered.
- `records.standardize_stratum_group_means_int(rows,target)`: closed `{group,stratum,value}` signed64 values. For each observed group in first encounter order, mean is weighted average of stratum sample means using target population shares. If any target stratum missing, mean null and missing_strata lists target-order missing keys; no redistribution. Empty rows accepted.
- `records.decompose_stratum_group_mean_gap_int(left,right)`: closed `{stratum,value}` signed64, both nonempty with identical observed stratum support (≤128). Total means and right-minus-left gap; symmetric decomposition into composition = sum(shareR-shareL)*(meanR+meanL)/2 and within = sum(shareR+shareL)*(meanR-meanL)/2. Reports exact per-stratum means, shares and contributions in left appearance order plus total gap and contributions. Algebraic identity only, no causal attribution.
- `records.compute_weighted_effective_sample_size_int(rows)`: closed `{key,weight}` with nonnegative signed64 weight. Per group first occurrence order, count, exact widened weight_sum and weight_square_sum decimal strings and Kish descriptive effective_size=(sum w)^2/sum w² (null for all-zero group). Does not account for clustering, dependence, sampling design or inferential validity.
- `records.compare_weighted_category_balance_int(left,right)`: closed `{category,weight}` nonnegative signed64 weight, each side total strictly positive. Category union first left then right encounter; emits left_present/right_present (zero weight distinct from absence), weighted shares and right-minus-left difference exact rational.
- `records.allocate_poststratified_integer_weights_int(sample,target)`: closed `{stratum,weight}` nonnegative base signed64 weights, every target stratum requires positive total base weight. Per stratum allocate population×weight/total floor, remaining units by largest exact remainder descending, tie original sample ordinal; output original ordinal,stratum,allocated signed64, exact calibrated stratum total. No statistical sampling procedure or population representativeness claim.

Literal identifiers ≤256 UTF8 bytes without U+FFFD, input records ≤4096, output ≤4096 records, standardized group×stratum work ≤32768, input/output JSON ≤1MiB. Cancellation/refusal no partial output; no guarantee of inference, causal effect, profit or source truth.

### Explicit sparse version vectors and causal delivery evidence

A vector clock is a JSON object mapping a literal nonempty actor name to a positive signed64 counter. Absent actor means zero, explicit zero is refused, empty object is zero clock. At most 64 components; actor names ≤256 UTF8 bytes without U+FFFD. Evidence only under caller-supplied vector semantics, no claim of actual causal order, delivery, or exactly-once external behavior.

- `records.compare_version_vector_pairs_int(pairs)`: closed `{left,right}` clock pairs; returns original ordinal and relation equal, before (componentwise ≤ and at least one <), after, concurrent (incomparable).
- `records.merge_version_vectors_int(vectors)`: array of clocks; componentwise maximum, zero clock for empty array; union must stay within 64 actors.
- `records.replay_vector_clock_events_int(events)`: closed `{actor,kind,message}` rows in given order (≤1024, ≤64 distinct actors), local requires message empty, send unique nonempty ID, receive previously sent ID from another actor, once per receiving actor. Start each actor at zero; receive merges captured send clock then increments own; local/send increment own; send captures incremented state. Outputs ordinal,actor,clock at each step. Not evidence that supplied event sequence occurred.
- `records.select_causally_maximal_versions_int(rows)`: closed `{key,id,clock,value}` rows, id globally unique, arbitrary JSON value preserved. Per key drop only rows strictly before a peer. Concurrent or equal clocks retain all such versions (no conflict resolution), original order.
- `records.find_version_vector_delivery_gaps_int(frontier,events)`: closed `{actor,counter,clock}` rows, own clock component must equal positive counter; unique actor/counter in list. Returns original ordinal,status (covered_counter if own counter ≤ frontier; ready if beyond and all predecessor/dependency requirements satisfied; otherwise waiting) and sorted literal actor missing records with actor,required,available. Own requirement counter-1, others declared component. Covered counter does not establish actual prior delivery and can still have missing dependencies; no mutation.
- `records.plan_causal_delivery_batches_int(frontier,events)`: same event contract, covered_counter input ordinals separated. Repeatedly take all currently ready events in original order (distinct actors), then atomically advance their components in private model before next round. Returns batches (ordinal arrays), covered (initially covered ordinals), blocked (ordinal,missing requirements after final round), frontier. Does not execute events or assume blocked ones will arrive. 

Pairs/vectors/rows bounded ≤4096 unless tighter; maximal version rows ≤2048 and sum squared group sizes ≤32768; delivery events ≤256, union ≤64 actors, planner dependency work ≤1,048,576 component checks. Serialized input/output ≤1MiB. All cancellation/refusal no partial output; no wall-clock or external action.

### Explicit service-span instrumentation evidence

All six accept `spans`: closed `{trace_id,span_id,parent_id,service,operation,start,end}` rows. Literal nonempty IDs/service/operation, parent_id null for root or same-trace span ID. Unique (trace_id,span_id); parent exists, parent graph acyclic and child interval fully contained within parent; strict signed64 nonempty half-open start/end. Out-of-order input and overlapping siblings accepted; multiple roots allowed per trace. Timing arithmetic exact widened decimal strings.

- `records.group_trace_service_occupancy_int(spans)`: per trace/service first appearance order, span_count, busy_ticks (union of all service spans), span_ticks (sum including overlaps), peak_concurrent (maximum simultaneous observed spans). Not CPU utilization or exclusive running time.
- `records.group_trace_service_edge_profiles_int(spans)`: direct parent-child edges crossing service labels only, grouped by parent_service/child_service across traces in first child encounter order, count, trace_count distinct, sum_ticks/min_ticks/max_ticks of observed child span durations.
- `records.find_trace_sibling_overlaps_int(spans)`: all non-root same-parent positive overlaps, original ordinal pairs in ascending nested input order, trace_id,parent_id,start/end and overlap_ticks. Root spans not considered siblings. Touching endpoints excluded.
- `records.materialize_trace_leaf_paths_int(spans)`: one root-to-leaf ancestry path per original leaf in input order, trace_id,leaf_ordinal, parallel arrays span_ids/services/operations. No scheduling, timing or inferred critical-path assertion.
- `records.group_trace_operation_profiles_int(spans)`: per service/operation across traces first appearance order, count, distinct trace_count, sum_ticks/min_ticks/max_ticks of observed span durations. No distribution inference.
- `records.compare_trace_service_overlap_int(spans)`: per unordered distinct service pair within trace in first service-group appearance order, exact busy-union both_ticks,left_only_ticks,right_only_ticks. Nested/overlapping spans within one service counted once. Shared time not evidence of causality.

Input ≤512 spans, all names ≤256 UTF8 bytes without U+FFFD, path output aggregate ≤32768 span IDs, overlap output ≤4096 rows, pairwise union comparisons ≤1,048,576 interval steps, JSON input/output ≤1MiB. Empty collection supported, cancellation/refusal no partial result. Explicit saved observations only; no real collection, causal/latency attribution, complete trace provenance or runtime correctness assertion.

### Wave 44: exact multi-label annotation evidence

These six offline transforms describe a fixed vocabulary and supplied annotation/prediction evidence; they do not train a model, estimate generalization, infer missing labels, or assume that the supplied reference is true. Each receives `vocabulary` (an ordered array of up to 64 distinct nonempty UTF-8 strings) and `rows` (up to 512 unique-id records, each exactly `{"id":string,"actual":array,"predicted":array}`). Both label arrays are unordered sets with no duplicates and every member must occur in the vocabulary. Empty sets, empty vocabulary and empty rows are valid. IDs and labels are bounded to 256 bytes; malformed types, unknown labels, repeated labels/IDs, excess fields, overlarge input/output and cancellation refuse the entire result. Output label sets always use declared vocabulary order. No input is mutated.

- `records.compare_multilabel_prediction_rows_int` returns one record per input row, with meaningful correct/missing/spurious label sets, exact reference and prediction cardinalities, and exact-match boolean.
- `records.group_multilabel_confusion_counts_int` returns the four per-label integer contingency cells in vocabulary order, including labels absent from both sides. Each label's cell sum equals the row count.
- `records.group_multilabel_error_patterns_int` groups rows by their ordered missing/spurious sets (ignoring correctly retained labels) with exact counts, including the all-empty exact-match pattern when observed; groups use first occurrence.
- `records.group_multilabel_cardinality_profiles_int` tallies the observed joint actual/predicted set sizes, independently of identities or exact-match status; groups use first occurrence.
- `records.group_multilabel_pair_cooccurrence_int` returns every distinct unordered vocabulary pair (lexicographic index order), with exact numbers of rows containing both labels in actual, predicted, and both sides. Values count joint pair presence, not independent label frequency.
- `records.audit_multilabel_exclusivity_constraints_int` additionally takes `constraints` (up to 2016 `{"left":label,"right":label}` records naming distinct known labels; reversed duplicate pairs conflict). Returns all and only violating row/pair observations with separate actual/predicted violation booleans, ordered by input row then constraint declaration. There is no transitive inference. The explicit pair orientation is preserved.

All outputs are bounded to 4096 records and 1 MiB serialized; oversized results refuse atomically. Counts are exact int64 and bounded by the input row limit. Run the standalone synthetic checker in `examples/data-transform-wave44` against a pinned CLI to verify both text and portable DSL, with independent set-based expected results.

### Exact multiclass probability evidence (millionths)
All six pure records atoms below take `vocabulary` (2–32 distinct nonempty strings, ordered) and `rows` (0–512 closed objects `{id, actual, scores}`, distinct nonempty ids; actual in vocabulary; scores in vocabulary order, unsigned exact int64 millionths summing to 1,000,000). Strings up to 256 UTF-8 bytes, replacement character refused. Calibration/threshold operations also take `cuts` (1–32 strictly increasing int64 millionths, starting at 0, no greater than 1,000,000). Bins are lower-inclusive, upper-exclusive except the final bin includes 1,000,000; zero-count bins retained. Input/output JSON bounded; invalid or over-limit input fails wholly, cancellation checked. No float rounding, tie breaking, calibration inference, model training or generalization assertion.

- `records.project_multiclass_probability_decisions_int`: input row order, id, top_labels in vocabulary order, confidence maximum score, margin maximum minus second score (including ties), certain_correct (unique top actual), possible_correct (actual among tied tops).
- `records.project_multiclass_actual_rank_bounds_int`: id, actual, actual_score, best_rank (1 + count strictly greater), worst_rank (count greater or equal), preserving row order.
- `records.group_multiclass_top_confidence_calibration_int`: one row per cut, lower, count, confidence_sum, certain_correct and possible_correct counts; exact denominator for mean confidence is count × 1,000,000 when nonempty.
- `records.group_multiclass_class_calibration_int`: vocabulary then cuts order, label, lower, count, score_sum, actual_count. Counts one-vs-rest outcomes for each class including zero-score and empty bins.
- `records.group_multiclass_pairwise_probability_margins_int`: vocabulary-order unordered pairs; restrict rows to actual equal to either label. left/right, left_higher, right_higher, equal, certain_correct, certain_incorrect, absolute_margin_sum. Tied comparisons excluded from certain counts, never silently resolved.
- `records.audit_multiclass_selective_thresholds_int`: cuts order, threshold, accepted (max score ≥ threshold), abstained, minimum_errors (actual not among top labels), maximum_errors (actual not unique top). No automatic threshold selection or deployment; caller chooses policy and independent data.

### Sampled-state temporal evidence
These six pure records operations consume `rows`: 0–512 closed `{entity,tick,state}` objects, at most 64 distinct entities, exact signed int64 ticks within ±10^15; strings nonempty, ≤256 UTF-8 bytes, replacement characters refused. Duplicate entity/tick refuses even if states agree. Sort by entity UTF-8 bytes, then numeric tick. Input/output bounded to 1 MiB and 4096 output rows; malformed/over-limit requests wholly refuse. Ticks are caller-defined units. Observations are not declarations of continuous state. No interpolated state, change instant, outage, missing-data mechanism, or absence inference.
- `records.project_sampled_state_transition_brackets_int`: adjacent samples with different states only, entity, before_tick, after_tick, before_state, after_state, gap. Multiple unobserved changes possible.
- `records.project_sampled_state_run_bounds_int`: maximal consecutive *observed* equal-state runs, entity, state, first_tick, last_tick, sample_count, previous_different_tick and next_different_tick (null if unavailable). Not continuous duration bounds.
- `records.group_sampled_state_pair_gap_bounds_int`: entity and ordered adjacent state pair (including equal), byte-lexicographic pair order; before_state, after_state, count, gap_sum, min_gap, max_gap. Gaps are sampling intervals.
- `records.audit_sampled_state_max_gap_int`: explicit max_gap int64 0..2×10^15. Emit entity, before_tick, after_tick, gap, excess for adjacent gaps strictly larger; does not check leading/trailing gaps.
- `records.project_sampled_state_at_cutoff_int`: queries (0–512 closed `{id,entity,tick}` rows with unique ids), input order; return id, entity, tick, before_tick/state and after_tick/state incl exact both sides, null where no observation, exact_sample boolean. Unknown entity has null brackets. No forward/backward fill.
- `records.group_sampled_state_observation_coverage_int`: windows (0–32 closed `{id,start,end}`, unique ids, ticks valid and start<end). Window input order then entity order. Half-open [start,end), overlaps allowed. Each known entity included even for no samples: window_id, entity, sample_count, first_tick/last_tick (null if none), observed_states distinct sorted bytes (empty when none). No claim that a window without observations was inactive.

### Longitudinal saved source evidence
Four pure records atoms take `rows`: 0–256 closed objects `{entity,source,tick,value}`, distinct entity/source/tick triples; signed int64 ticks, nonempty literal strings (up to 256 UTF-8 bytes, replacement character refused), at most 64 entities and 16 observed sources per entity. Input/output 1 MiB, 4096 output rows; errors whole, no truncation. Order entity, source/pair byte-lexicographic, then tick. Only sources actually observed for each entity are considered.
- `records.group_source_pair_capture_agreement_int`: each observed source pair, union of tick sets, counts left_only/right_only/agreed/disagreed. Neither missing source sample nor disagreement establishes false data.
- `records.project_source_conflict_capture_runs_int`: maximal consecutive joint disagreements on each pair's union capture ticks; a unilateral capture or agreement breaks a run. Return entity, left_source/right_source, first_tick/last_tick and joint_disagreement_count. Not continuous disagreement or missing-data inference.
- `records.audit_source_value_reversals_int`: consecutive observed A–B–A scalar triple with A≠B per entity/source, returns first/middle/last tick, returned_value/middle_value. Flags observed reversal, not error or corruption.
- `records.project_source_transition_pair_overlaps_int`: each ordered lexical pair of sources, adjacent changed sample pairs with same before/after values, intersect their possible change intervals (left-open/right-closed); nonempty intersection only. Returns both before/after tick pairs, values, overlap_start_exclusive/overlap_end_inclusive. Unobserved changes may occur; no causal, synchronization or same-event identity assertion.
