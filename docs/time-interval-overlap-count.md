# Count overlap pairs with bounded witnesses

`time.count_interval_overlaps@1.0.0 {rows:records,witness_limit:int64} → object`
accepts up to 1,024 exact records `{id:string,start:int64,end:int64}`.
IDs are unique, nonempty, case-sensitive, valid UTF-8, at most 64 bytes. Each
half-open interval has `start < end`. Bounds use the caller's units and the
entire signed int64 range. Intervals may overlap within the set. No time zone,
calendar, source priority, duration unit, or coincidence between IDs is
inferred. Empty records are allowed. Invalid rows reject the whole call.

The result contains:

- `pair_count`, the exact number of distinct unordered overlapping pairs,
  including pairs not returned as witnesses. No self-pairs; touching endpoints
  do not overlap.
- `witnesses`, the first up to `witness_limit` pairs (integer 0–64), in the
  order the later interval is encountered after sorting by start (source order
  for ties), then in that same order among earlier active intervals. Each row
  is `{left_id,right_id,start,end}` with the original IDs and exact intersection
  endpoints. No duration difference is calculated; even an intersection
  spanning the signed bounds is representable as endpoints.
- `truncated`, true exactly when `pair_count` exceeds the number of witnesses.
  A witness limit of zero is a count-only query.

A min-heap expires every active interval ending at or before the next start.
Every remaining active interval contributes one new pair. At most 64 earlier
prefix scans collect the witnesses; memory is linear in input size plus the
bounded report. This operation performs no I/O or inference. It does not
replace two-set full pair output or determine whether an overlap is erroneous.
